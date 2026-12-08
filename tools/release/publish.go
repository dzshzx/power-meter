package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var releaseTag = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// semver 表示发布版本号：主版本、次版本、修订号。
type semver [3]int

func (v semver) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

func parseTag(tag string) (semver, bool) {
	m := releaseTag.FindStringSubmatch(tag)
	if m == nil {
		return semver{}, false
	}
	var v semver
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return semver{}, false
		}
		v[i] = n
	}
	return v, true
}

// highest 返回 tags 中版本号最大的 vX.Y.Z 标签；不符合格式的标签予以忽略。
func highest(tags []string) (semver, string, bool) {
	var best semver
	name := ""
	for _, tag := range tags {
		if v, ok := parseTag(tag); ok && (name == "" || slices.Compare(v[:], best[:]) > 0) {
			best, name = v, tag
		}
	}
	return best, name, name != ""
}

// releaseVersion 计算本次发版构建应使用的版本号。已发版是指提交上存在 vX.Y.Z 标签
// 且存在同名已发布 Release；若仅存在标签而无已发布 Release，说明上次发版未完成，
// 本次沿用该版本号继续。否则基于最大标签按 bump 递增。published 用于列出已发布的
// Release，仅当当前提交已有标签时才调用。note 说明版本号的选定依据。
func releaseVersion(tags, headTags []string, published func() ([]string, error), bump string, dryRun bool) (version, note string, err error) {
	base, _, ok := highest(tags)
	if !ok {
		return "", "", errors.New("no vX.Y.Z tag: the version baseline is unknown")
	}
	if head, headTag, onHead := highest(headTags); onHead {
		names, err := published()
		if err != nil {
			return "", "", err
		}
		if !slices.Contains(names, headTag) {
			return fits(head, "resuming "+headTag+": the tag is on this commit but its Release is not published")
		}
		if !dryRun {
			return "", "", fmt.Errorf("这个提交已发过版（tag 为 %s，对应 Release 已发布）", headTag)
		}
		note = headTag + " is already released from this commit; the dry run previews the next bump. "
	}
	next := base
	switch bump {
	case "patch":
		next[2]++
	case "minor":
		next = semver{base[0], base[1] + 1, 0}
	case "major":
		next = semver{base[0] + 1, 0, 0}
	default:
		return "", "", fmt.Errorf("unknown bump %q", bump)
	}
	return fits(next, note+"baseline v"+base.String()+", bump "+bump)
}

// fits 校验版本号各字段是否均不超过 Windows 文件版本字段的 16 位上限。
func fits(v semver, note string) (string, string, error) {
	for _, n := range v {
		if n > 65535 {
			return "", "", fmt.Errorf("version %s does not fit a Windows file version", v)
		}
	}
	return v.String(), note, nil
}

// runNextVersion 在 GitHub Actions 中输出当前提交发版流程所需的 version=X.Y.Z 与 tag=vX.Y.Z。
func runNextVersion(args []string) error {
	fs := flag.NewFlagSet("next-version", flag.ContinueOnError)
	bump := fs.String("bump", "", "patch, minor or major")
	dryRun := fs.Bool("dry-run", false, "a dry run, which may run on any branch")
	branch := fs.String("branch", "", "the default branch, the only one a release runs on")
	if err := parse(fs, args, "bump", "branch"); err != nil {
		return err
	}
	env, err := actionsEnv("GITHUB_REF", "GITHUB_SHA", "GITHUB_REPOSITORY")
	if err != nil {
		return err
	}
	if ref := env["GITHUB_REF"]; !*dryRun && ref != "refs/heads/"+*branch {
		return fmt.Errorf("a release (dry_run=false) must run on %s; this run is on %s", *branch, ref)
	}
	tags, err := commandLines("git", "tag", "--list", "v*")
	if err != nil {
		return err
	}
	headTags, err := commandLines("git", "tag", "--points-at", env["GITHUB_SHA"])
	if err != nil {
		return err
	}
	published := func() ([]string, error) {
		out, err := gh("api", "repos/"+env["GITHUB_REPOSITORY"]+"/releases?per_page=100", "--paginate",
			"--jq", ".[] | select(.draft | not) | .tag_name")
		return strings.Fields(out), err
	}
	version, note, err := releaseVersion(tags, headTags, published, *bump, *dryRun)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "release v%s (dry_run=%t): %s\n", version, *dryRun, note)
	fmt.Printf("version=%s\ntag=v%s\n", version, version)
	return nil
}

// runPublish 在 GitHub Actions 中汇总 package 输出的发布文件，并在非 dry-run 时将其作为
// 当前提交的 Release 发布。执行顺序：清理该标签残留的草稿 Release、创建包含全部发布文件的草稿、
// 通过 API 为当前提交创建标签、最后转为正式发布。若中途失败可重新运行发版流程恢复：
// next-version 会自动续接已创建标签但尚未正式发布的提交。
func runPublish(args []string) error {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	version := fs.String("version", "", "release version X.Y.Z")
	assets := fs.String("assets", "", "the directory package wrote")
	dryRun := fs.Bool("dry-run", false, "only summarize")
	if err := parse(fs, args, "version", "assets"); err != nil {
		return err
	}
	env, err := actionsEnv("GITHUB_SHA", "GITHUB_REPOSITORY")
	if err != nil {
		return err
	}
	if err := checkAssets(*assets, *version); err != nil {
		return err
	}
	tag, sha := "v"+*version, env["GITHUB_SHA"]
	summary, files, err := releaseSummary(*assets, tag, sha, *dryRun)
	if err != nil {
		return err
	}
	fmt.Print(summary)
	if path := os.Getenv("GITHUB_STEP_SUMMARY"); path != "" {
		if err := appendFile(path, summary); err != nil {
			return err
		}
	}
	if *dryRun {
		return nil
	}
	return publishRelease(env["GITHUB_REPOSITORY"], tag, sha, files)
}

// releaseSummary 生成发版摘要：包含版本号、源提交以及每个资产及其 SHA-256 校验值；
// files 返回所有资产的路径列表。
func releaseSummary(dir, tag, sha string, dryRun bool) (summary string, files []string, err error) {
	heading := "Releasing " + tag
	if dryRun {
		heading = "Dry run: would release " + tag
	}
	lines := []string{"## " + heading, "", "- version: `" + tag + "`", "- source_commit: `" + sha + "`", "",
		"| asset | sha256 |", "| --- | --- |"}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil, err
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		sum, err := fileHash(path)
		if err != nil {
			return "", nil, err
		}
		lines = append(lines, "| "+e.Name()+" | `"+sum+"` |")
		files = append(files, path)
	}
	return strings.Join(lines, "\n") + "\n", files, nil
}

func publishRelease(repo, tag, sha string, files []string) error {
	if err := deleteDrafts(repo, tag); err != nil {
		return err
	}
	create := append([]string{"release", "create", tag}, files...)
	create = append(create, "--repo", repo, "--draft", "--target", sha, "--title", tag,
		"--notes", "source_commit: "+sha, "--generate-notes")
	if _, err := gh(create...); err != nil {
		return err
	}
	if err := tagCommit(repo, tag, sha); err != nil {
		return err
	}
	_, err := gh("release", "edit", tag, "--repo", repo, "--verify-tag", "--draft=false")
	return err
}

// deleteDrafts 删除同一标签在失败运行后残留的草稿 Release。
func deleteDrafts(repo, tag string) error {
	out, err := gh("api", "repos/"+repo+"/releases?per_page=100", "--paginate",
		"--jq", ".[] | select(.draft) | [.id, .tag_name] | @tsv")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(out, "\n") {
		id, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || name != tag {
			continue
		}
		if _, err := gh("api", "-X", "DELETE", "repos/"+repo+"/releases/"+id); err != nil {
			return err
		}
	}
	return nil
}

// tagCommit 通过 API 在 sha 上创建附注标签；若标签已存在且指向 sha 则直接通过。
func tagCommit(repo, tag, sha string) error {
	api := "repos/" + repo
	out, err := gh("api", api+"/git/matching-refs/tags/"+tag, "--jq", ".[] | [.ref, .object.type, .object.sha] | @tsv")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) != 3 || fields[0] != "refs/tags/"+tag {
			continue
		}
		commit := fields[2]
		if fields[1] == "tag" {
			if commit, err = gh("api", api+"/git/tags/"+fields[2], "--jq", ".object.sha"); err != nil {
				return err
			}
		}
		if commit != sha {
			return fmt.Errorf("tag %s already points at %s, not %s", tag, commit, sha)
		}
		fmt.Printf("tag %s already points at this commit\n", tag)
		return nil
	}
	object, err := gh("api", api+"/git/tags", "-f", "tag="+tag, "-f", "message=Release "+tag,
		"-f", "object="+sha, "-f", "type=commit", "--jq", ".sha")
	if err != nil {
		return err
	}
	_, err = gh("api", api+"/git/refs", "-f", "ref=refs/tags/"+tag, "-f", "sha="+object, "--silent")
	return err
}

// gh 调用 GitHub CLI 并返回去除首尾空白的输出；测试中可替换此变量。
var gh = func(args ...string) (string, error) {
	return runGH(nil, args...)
}

func runGH(stdin []byte, args ...string) (string, error) {
	cmd := exec.Command("gh", args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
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

// commandLines 执行命令并返回按空白分割的输出词元。
func commandLines(name string, args ...string) ([]string, error) {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("%s %v: %w", name, args, err)
	}
	return strings.Fields(string(out)), nil
}

// actionsEnv 读取 GitHub Actions 为每个步骤注入的环境变量。
func actionsEnv(names ...string) (map[string]string, error) {
	env := map[string]string{}
	for _, name := range names {
		if env[name] = os.Getenv(name); env[name] == "" {
			return nil, errors.New(name + " is not set: this command runs in GitHub Actions")
		}
	}
	return env, nil
}

func appendFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
