package updater

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// SchemaVersion 是当前支持的更新清单架构版本。
	SchemaVersion = 1
	// MaxManifestBytes 限制单个更新清单响应体上限（1 MiB）。
	MaxManifestBytes = 1 << 20
	// MetadataTimeout 是单个元数据请求超时时间。
	MetadataTimeout = 10 * time.Second
	maxRedirects    = 10
)

// Asset 描述单个待下载发布文件的元信息与候选 HTTPS 下载源。
type Asset struct {
	Name   string   `json:"name"`
	Size   int64    `json:"size"`
	SHA256 string   `json:"sha256"`
	URLs   []string `json:"urls"`
}

// Assets 保存安装包与便携版两类发布文件。
type Assets struct {
	Installer Asset `json:"installer"`
	Portable  Asset `json:"portable"`
}

// Manifest 描述 update.json 更新清单结构。
type Manifest struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       string `json:"version"`
	Tag           string `json:"tag"`
	PublishedAt   string `json:"publishedAt"`
	Changelog     string `json:"changelog"`
	ReleaseURL    string `json:"releaseUrl"`
	Assets        Assets `json:"assets"`
}

// MetadataSource 定义一个更新清单源及其属性。
type MetadataSource struct {
	URL           string
	Authoritative bool
	GitHubAPI     bool
}

// DefaultMetadataSources 返回指向 update-manifest 分支的 6 个默认 HTTPS 元数据源。
func DefaultMetadataSources() []MetadataSource {
	return []MetadataSource{
		{
			URL:           "https://api.github.com/repos/dzshzx/power-meter/contents/update.json?ref=update-manifest",
			Authoritative: true,
			GitHubAPI:     true,
		},
		{URL: "https://raw.githubusercontent.com/dzshzx/power-meter/update-manifest/update.json"},
		{URL: "https://cdn.jsdelivr.net/gh/dzshzx/power-meter@update-manifest/update.json"},
		{URL: "https://fastly.jsdelivr.net/gh/dzshzx/power-meter@update-manifest/update.json"},
		{URL: "https://gcore.jsdelivr.net/gh/dzshzx/power-meter@update-manifest/update.json"},
		{URL: "https://cdn.statically.io/gh/dzshzx/power-meter/update-manifest/update.json"},
	}
}

// IsValidSHA256 判断 s 是否为 64 位小写十六进制 SHA-256 摘要。
func IsValidSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isHexLower := c >= 'a' && c <= 'f'
		if !isDigit && !isHexLower {
			return false
		}
	}
	return true
}

// ValidateManifest 校验更新清单各字段合法性，并对资产 URL 执行去重。
func ValidateManifest(m *Manifest) error {
	if m == nil {
		return errors.New("清单为空")
	}
	if m.SchemaVersion != SchemaVersion {
		return fmt.Errorf("不支持的清单架构版本 %d", m.SchemaVersion)
	}
	ver, err := ParseVersion(m.Version)
	if err != nil || ver.IsDev() {
		return fmt.Errorf("清单版本号无效：%q", m.Version)
	}
	m.Version = ver.String()
	if err := validateAsset("installer", &m.Assets.Installer); err != nil {
		return err
	}
	return validateAsset("portable", &m.Assets.Portable)
}

func validateAsset(kind string, a *Asset) error {
	name := strings.TrimSpace(a.Name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) ||
		strings.Contains(name, "..") || filepath.Base(name) != name || filepath.VolumeName(name) != "" {
		return fmt.Errorf("%s 资产文件名无效：%q", kind, a.Name)
	}
	a.Name = name
	if a.Size <= 0 {
		return fmt.Errorf("%s 资产大小无效：%d", kind, a.Size)
	}
	if !IsValidSHA256(a.SHA256) {
		return fmt.Errorf("%s 资产 SHA-256 无效", kind)
	}
	urls, err := normalizeHTTPSURLs(a.URLs)
	if err != nil {
		return fmt.Errorf("%s 资产下载地址无效：%w", kind, err)
	}
	a.URLs = urls
	return nil
}

func normalizeHTTPSURLs(raw []string) ([]string, error) {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		u := strings.TrimSpace(item)
		if err := CheckHTTPSURL(u); err != nil {
			return nil, err
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	if len(out) == 0 {
		return nil, errors.New("下载地址列表为空")
	}
	return out, nil
}

// CheckHTTPSURL 校验 raw 是否为包含主机名的合法 HTTPS 地址。
func CheckHTTPSURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" {
		return fmt.Errorf("仅允许 HTTPS 地址：%q", raw)
	}
	return nil
}

// githubContentsEnvelope 兼容 GitHub Contents API 的默认 base64 包装响应。
type githubContentsEnvelope struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

// DecodeManifestPayload 解析并校验清单字节；allowGitHubWrapper 为 true 时兼容 Contents API base64 包装。
func DecodeManifestPayload(body []byte, allowGitHubWrapper bool) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(body, &m); err == nil && m.SchemaVersion != 0 {
		if err := ValidateManifest(&m); err != nil {
			return nil, err
		}
		return &m, nil
	}
	if !allowGitHubWrapper {
		return nil, errors.New("无法解析更新清单")
	}
	var env githubContentsEnvelope
	if err := json.Unmarshal(body, &env); err != nil || !strings.EqualFold(env.Encoding, "base64") || env.Content == "" {
		return nil, errors.New("无法解析 GitHub Contents 清单包装")
	}
	cleaned := strings.NewReplacer("\n", "", "\r", "", " ", "", "\t", "").Replace(env.Content)
	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("解码 GitHub Contents 失败：%w", err)
	}
	var wrapped Manifest
	if err := json.Unmarshal(decoded, &wrapped); err != nil {
		return nil, fmt.Errorf("解析解码后的更新清单失败：%w", err)
	}
	if err := ValidateManifest(&wrapped); err != nil {
		return nil, err
	}
	return &wrapped, nil
}

type sourceResult struct {
	authoritative bool
	manifest      *Manifest
	version       Semver
	err           error
}

const authConvergeWindow = 400 * time.Millisecond

// FetchManifest 并发拉取所有元数据源，并按权威优先、最高版本、同版本哈希一致性规则选出最终清单。
// 当权威源成功返回后，最多等待短暂收敛窗口收集其余已返回镜像以检查同版本冲突，随后取消慢镜像。
func FetchManifest(ctx context.Context, client *http.Client, sources []MetadataSource, userAgent string) (*Manifest, error) {
	if len(sources) == 0 {
		return nil, errors.New("未配置更新元数据源")
	}
	httpClient := HTTPSOnlyClient(client)
	now := time.Now().Unix()
	fetchCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	ch := make(chan sourceResult, len(sources))
	authTotal := 0
	for _, src := range sources {
		if src.Authoritative {
			authTotal++
		}
		go func(s MetadataSource) {
			m, err := fetchSingleSource(fetchCtx, httpClient, s, userAgent, now)
			res := sourceResult{authoritative: s.Authoritative, manifest: m, err: err}
			if err == nil {
				res.version, _ = ParseVersion(m.Version)
			}
			ch <- res
		}(src)
	}
	results := collectSourceResults(ch, len(sources), authTotal, cancel)
	return selectManifest(results)
}

func collectSourceResults(ch <-chan sourceResult, total, authTotal int, cancel context.CancelFunc) []sourceResult {
	results := make([]sourceResult, 0, total)
	authDone, authOK := 0, false
	var converge <-chan time.Time
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for len(results) < total {
		select {
		case res := <-ch:
			results = append(results, res)
			if res.authoritative {
				authDone++
				if res.err == nil {
					authOK = true
				}
				if authOK && authDone == authTotal && len(results) < total && timer == nil {
					timer = time.NewTimer(authConvergeWindow)
					converge = timer.C
				}
			}
		case <-converge:
			cancel()
			return results
		}
	}
	return results
}

func fetchSingleSource(ctx context.Context, client *http.Client, src MetadataSource, userAgent string, ts int64) (*Manifest, error) {
	reqURL, err := appendCacheBuster(src.URL, ts)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, MetadataTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	if src.GitHubAPI {
		req.Header.Set("Accept", "application/vnd.github.raw+json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > MaxManifestBytes {
		return nil, errors.New("清单响应体超过 1 MiB 上限")
	}
	return DecodeManifestPayload(body, src.GitHubAPI)
}

func appendCacheBuster(rawURL string, ts int64) (string, error) {
	if err := CheckHTTPSURL(rawURL); err != nil {
		return "", err
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("_t", strconv.FormatInt(ts, 10))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func selectManifest(results []sourceResult) (*Manifest, error) {
	var valid []sourceResult
	var firstErr error
	var auth *sourceResult
	for i := range results {
		r := &results[i]
		if r.err != nil || r.manifest == nil {
			if firstErr == nil && r.err != nil {
				firstErr = r.err
			}
			continue
		}
		valid = append(valid, *r)
		if r.authoritative && auth == nil {
			auth = r
		}
	}
	if len(valid) == 0 {
		if firstErr != nil {
			return nil, fmt.Errorf("所有更新源均不可用：%w", firstErr)
		}
		return nil, errors.New("所有更新源均不可用")
	}
	chosen := valid[0]
	if auth != nil {
		chosen = *auth
	} else {
		for _, r := range valid[1:] {
			if r.version.Compare(chosen.version) > 0 {
				chosen = r
			}
		}
	}
	if err := ensureConsistentVersion(chosen.manifest, chosen.version, valid); err != nil {
		return nil, err
	}
	return chosen.manifest, nil
}

func ensureConsistentVersion(base *Manifest, ver Semver, results []sourceResult) error {
	for _, r := range results {
		if r.version.Compare(ver) != 0 {
			continue
		}
		if !sameAssetHashes(base, r.manifest) {
			return fmt.Errorf("版本 v%s 在不同更新源中的 SHA-256 不一致，已拒绝更新", ver.String())
		}
	}
	return nil
}

func sameAssetHashes(a, b *Manifest) bool {
	return a.Assets.Installer.SHA256 == b.Assets.Installer.SHA256 &&
		a.Assets.Portable.SHA256 == b.Assets.Portable.SHA256
}

// HTTPSOnlyClient 基于 base 返回只允许 HTTPS 重定向（且限制最大跳转次数）的 HTTP 客户端副本。
func HTTPSOnlyClient(base *http.Client) *http.Client {
	var c http.Client
	if base != nil {
		c = *base
	}
	prevRedirect := c.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("禁止重定向到非 HTTPS 地址：%s", req.URL.String())
		}
		if len(via) >= maxRedirects {
			return errors.New("重定向次数过多")
		}
		if prevRedirect != nil {
			return prevRedirect(req, via)
		}
		return nil
	}
	return &c
}

// FormatPublishedAt 严格按 RFC3339 解析带时区的发布时间，转为 loc 后格式化为 "2006-01-02 15:04"。
// 空串或非法格式返回空串。
func FormatPublishedAt(raw string, loc *time.Location) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return ""
	}
	if loc == nil {
		loc = time.Local
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

var (
	reHeading    = regexp.MustCompile(`^#{1,6}\s+`)
	reBullet     = regexp.MustCompile(`^[-*+]\s+`)
	reMDLink     = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	reBoldStar   = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reBoldUnder  = regexp.MustCompile(`__([^_]+)__`)
	reInlineCode = regexp.MustCompile("`([^`]+)`")
)

// CleanChangelog 去除 source_commit 机器行与常见 Markdown 标记，将列表行转为 "• " 并压缩多余空行。
func CleanChangelog(raw string) string {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	rawLines := strings.Split(text, "\n")

	out := make([]string, 0, len(rawLines))
	blankPending := false
	for _, line := range rawLines {
		cleaned, skip := cleanChangelogLine(line)
		if skip {
			continue
		}
		if cleaned == "" {
			if len(out) > 0 {
				blankPending = true
			}
			continue
		}
		if blankPending {
			out = append(out, "")
			blankPending = false
		}
		out = append(out, cleaned)
	}
	return strings.Join(out, "\n")
}

func cleanChangelogLine(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", false
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "source_commit:") {
		return "", true
	}
	trimmed = reHeading.ReplaceAllString(trimmed, "")
	if reBullet.MatchString(trimmed) {
		trimmed = "• " + reBullet.ReplaceAllString(trimmed, "")
	}
	trimmed = reMDLink.ReplaceAllString(trimmed, "$1")
	trimmed = reBoldStar.ReplaceAllString(trimmed, "$1")
	trimmed = reBoldUnder.ReplaceAllString(trimmed, "$1")
	trimmed = reInlineCode.ReplaceAllString(trimmed, "$1")
	return strings.TrimSpace(trimmed), false
}
