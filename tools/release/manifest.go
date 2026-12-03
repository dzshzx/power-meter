package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/power-meter/internal/updater"
)

const (
	defaultManifestBranch = "update-manifest"
	defaultRepo           = "dzshzx/power-meter"
	maxProxyMirrors       = 5
	probeTimeout          = 30 * time.Second
)

// proxyHosts 是发版时并发探测的候选第三方 GitHub 下载反代池。
var proxyHosts = []string{
	"ghfast.top",
	"gh-proxy.com",
	"ghproxy.net",
	"gh.llkk.cc",
	"ghp.keleyaa.com",
	"gh.monlor.com",
	"xget.xi-xu.me",
	"gh-proxy.org",
	"ghproxy.cc",
	"hub.gitmirror.com",
}

// runManifest 生成并自校验 update.json；非 dry-run 时并发探测可用反代并原子写入指定清单分支。
func runManifest(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ContinueOnError)
	version := fs.String("version", "", "release version X.Y.Z")
	assetsDir := fs.String("assets", "", "the directory package wrote")
	dryRun := fs.Bool("dry-run", false, "build and validate manifest without probing proxies or pushing")
	branch := fs.String("branch", defaultManifestBranch, "orphan branch for update.json")
	if err := parse(fs, args, "version", "assets"); err != nil {
		return err
	}
	if !regexp.MustCompile(versionFormat).MatchString(*version) {
		return fmt.Errorf("version %q is not X.Y.Z", *version)
	}
	repo := os.Getenv("GITHUB_REPOSITORY")
	if repo == "" {
		if !*dryRun {
			return errors.New("GITHUB_REPOSITORY is not set: this command runs in GitHub Actions")
		}
		repo = defaultRepo
	}
	manifest, err := buildManifest(context.Background(), *version, *assetsDir, repo, *dryRun, &http.Client{})
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if *dryRun {
		fmt.Printf("dry-run manifest for v%s (branch %s):\n%s", *version, *branch, string(data))
		return nil
	}
	return publishManifestBranch(repo, *branch, *version, data)
}

type releaseInfo struct {
	Body        string `json:"body"`
	PublishedAt string `json:"published_at"`
	HTMLURL     string `json:"html_url"`
}

func fetchReleaseInfo(repo, tag string, dryRun bool) (releaseInfo, error) {
	if dryRun {
		return releaseInfo{
			Body:        "Dry run release notes for " + tag,
			PublishedAt: time.Now().UTC().Format(time.RFC3339),
			HTMLURL:     fmt.Sprintf("https://github.com/%s/releases/tag/%s", repo, tag),
		}, nil
	}
	out, err := gh("api", "repos/"+repo+"/releases/tags/"+tag)
	if err != nil {
		return releaseInfo{}, err
	}
	var info releaseInfo
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return releaseInfo{}, fmt.Errorf("decode release info: %w", err)
	}
	if info.HTMLURL == "" {
		info.HTMLURL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", repo, tag)
	}
	return info, nil
}

func buildManifest(ctx context.Context, version, assetsDir, repo string, dryRun bool, client *http.Client) (*updater.Manifest, error) {
	tag := "v" + version
	info, err := fetchReleaseInfo(repo, tag, dryRun)
	if err != nil {
		return nil, err
	}
	installer, err := buildAssetEntry(ctx, assetsDir, installerAsset(version), repo, tag, dryRun, client)
	if err != nil {
		return nil, err
	}
	portable, err := buildAssetEntry(ctx, assetsDir, portableAsset(version), repo, tag, dryRun, client)
	if err != nil {
		return nil, err
	}
	m := &updater.Manifest{
		SchemaVersion: updater.SchemaVersion,
		Version:       version,
		Tag:           tag,
		PublishedAt:   info.PublishedAt,
		Changelog:     info.Body,
		ReleaseURL:    info.HTMLURL,
		Assets: updater.Assets{
			Installer: installer,
			Portable:  portable,
		},
	}
	if err := updater.ValidateManifest(m); err != nil {
		return nil, fmt.Errorf("generated manifest invalid: %w", err)
	}
	return m, nil
}

func buildAssetEntry(ctx context.Context, assetsDir, name, repo, tag string, dryRun bool, client *http.Client) (updater.Asset, error) {
	path := filepath.Join(assetsDir, name)
	stat, err := os.Stat(path)
	if err != nil {
		return updater.Asset{}, err
	}
	sum, err := fileHash(path)
	if err != nil {
		return updater.Asset{}, err
	}
	officialURL := fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", repo, tag, name)
	urls := []string{officialURL}
	if !dryRun {
		candidates := candidateProxyURLs(officialURL)
		urls = probeAssetURLs(ctx, client, candidates, officialURL, stat.Size(), sum, maxProxyMirrors)
	}
	return updater.Asset{
		Name:   name,
		Size:   stat.Size(),
		SHA256: sum,
		URLs:   urls,
	}, nil
}

func candidateProxyURLs(officialURL string) []string {
	out := make([]string, 0, len(proxyHosts))
	ghPath := strings.TrimPrefix(officialURL, "https://github.com/")
	for _, host := range proxyHosts {
		if host == "xget.xi-xu.me" {
			out = append(out, "https://xget.xi-xu.me/gh/"+ghPath)
			continue
		}
		out = append(out, "https://"+host+"/"+officialURL)
	}
	return out
}

type probeHit struct {
	index   int
	host    string
	url     string
	elapsed time.Duration
}

// probeAssetURLs 并发探测候选反代，仅保留 HTTPS、2xx、非 HTML 且完整字节 SHA-256 与大小一致的地址；
// 按耗时升序最多取 maxProxies 个不同主机，并在末尾始终追加官方下载 URL。
func probeAssetURLs(ctx context.Context, baseClient *http.Client, candidates []string, officialURL string, wantSize int64, wantSHA256 string, maxProxies int) []string {
	client := probeHTTPClient(baseClient)
	hits := make([]probeHit, 0, len(candidates))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for i, rawURL := range candidates {
		wg.Add(1)
		go func(idx int, target string) {
			defer wg.Done()
			elapsed, host, err := probeSingleURL(ctx, client, target, wantSize, wantSHA256)
			if err != nil {
				fmt.Fprintf(os.Stderr, "manifest: proxy skipped (%s): %v\n", target, err)
				return
			}
			mu.Lock()
			hits = append(hits, probeHit{index: idx, host: host, url: target, elapsed: elapsed})
			mu.Unlock()
		}(i, rawURL)
	}
	wg.Wait()

	slices.SortFunc(hits, func(a, b probeHit) int {
		if c := cmp.Compare(a.elapsed, b.elapsed); c != 0 {
			return c
		}
		return cmp.Compare(a.index, b.index)
	})

	selected := make([]string, 0, maxProxies+1)
	seenHost := map[string]struct{}{}
	for _, h := range hits {
		if len(selected) >= maxProxies {
			break
		}
		if _, dup := seenHost[h.host]; dup {
			continue
		}
		seenHost[h.host] = struct{}{}
		selected = append(selected, h.url)
	}
	if len(selected) < maxProxies {
		fmt.Fprintf(os.Stderr, "manifest: found %d/%d verified proxies for %s; proceeding with official fallback\n",
			len(selected), maxProxies, filepath.Base(officialURL))
	}
	if !slices.Contains(selected, officialURL) {
		selected = append(selected, officialURL)
	}
	return selected
}

func probeHTTPClient(base *http.Client) *http.Client {
	var c http.Client
	if base != nil {
		c = *base
	}
	prev := c.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("non-https redirect: %s", req.URL.String())
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if prev != nil {
			return prev(req, via)
		}
		return nil
	}
	return &c
}

func probeSingleURL(ctx context.Context, client *http.Client, rawURL string, wantSize int64, wantSHA256 string) (time.Duration, string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" {
		return 0, "", errors.New("not an https URL")
	}
	reqCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, "", err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	if resp.Request == nil || resp.Request.URL == nil || !strings.EqualFold(resp.Request.URL.Scheme, "https") {
		return 0, "", errors.New("final URL is not https")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return 0, "", errors.New("HTML response rejected")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(resp.Body, wantSize+1))
	if err != nil {
		return 0, "", err
	}
	if n != wantSize {
		return 0, "", fmt.Errorf("size %d != want %d", n, wantSize)
	}
	gotHash := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(gotHash), []byte(wantSHA256)) != 1 {
		return 0, "", errors.New("sha256 mismatch")
	}
	return time.Since(start), strings.ToLower(parsed.Host), nil
}

// publishManifestBranch 通过 GitHub Git Data API 将 update.json 原子写入独立清单分支；
// 分支不存在时创建无父提交的孤立提交并建立该分支，绝不触碰主分支。
func publishManifestBranch(repo, branch, version string, content []byte) error {
	if branch == "" || branch == "master" || branch == "main" {
		return fmt.Errorf("refusing to write manifest to protected branch %q", branch)
	}
	api := "repos/" + repo
	parentSHA, err := findBranchHead(api, branch)
	if err != nil {
		return err
	}
	blobSHA, err := ghPostJSON(api+"/git/blobs", map[string]any{
		"content":  base64.StdEncoding.EncodeToString(content),
		"encoding": "base64",
	})
	if err != nil {
		return err
	}
	treeSHA, err := ghPostJSON(api+"/git/trees", map[string]any{
		"tree": []map[string]string{{
			"path": "update.json",
			"mode": "100644",
			"type": "blob",
			"sha":  blobSHA,
		}},
	})
	if err != nil {
		return err
	}
	parents := []string{}
	if parentSHA != "" {
		parents = []string{parentSHA}
	}
	commitSHA, err := ghPostJSON(api+"/git/commits", map[string]any{
		"message": "Update manifest for v" + version,
		"tree":    treeSHA,
		"parents": parents,
	})
	if err != nil {
		return err
	}
	if parentSHA == "" {
		_, err = ghWithJSON("POST", api+"/git/refs", map[string]any{
			"ref": "refs/heads/" + branch,
			"sha": commitSHA,
		}, false)
		return err
	}
	_, err = ghWithJSON("PATCH", api+"/git/refs/heads/"+branch, map[string]any{
		"sha": commitSHA,
	}, false)
	return err
}

func findBranchHead(api, branch string) (string, error) {
	out, err := gh("api", api+"/git/matching-refs/heads/"+branch, "--jq", ".[] | [.ref, .object.sha] | @tsv")
	if err != nil {
		return "", err
	}
	wantRef := "refs/heads/" + branch
	for _, line := range strings.Split(out, "\n") {
		ref, sha, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && ref == wantRef {
			return sha, nil
		}
	}
	return "", nil
}

func ghPostJSON(endpoint string, payload any) (string, error) {
	return ghWithJSON("POST", endpoint, payload, true)
}

func ghWithJSON(method, endpoint string, payload any, wantSHA bool) (string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	args := []string{"api", "--method", method, endpoint, "--input", "-"}
	if wantSHA {
		args = append(args, "--jq", ".sha")
	} else {
		args = append(args, "--silent")
	}
	return ghInput(body, args...)
}

// ghInput 通过标准输入向 gh CLI 传递 JSON 负载；测试中可替换此变量。
var ghInput = func(stdin []byte, args ...string) (string, error) {
	cmd := exec.Command("gh", args...)
	cmd.Stdin = bytes.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("%w: %s", err, bytes.TrimSpace(exit.Stderr))
		}
		return "", fmt.Errorf("gh %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}
