// Command fonts 将窗口绘制所需的 MiSans 字体裁剪为应用实际展示的字符子集，
// 写入 internal/fonts/misans 供 go:embed 嵌入（详见 subset.go）。
// 字体文件源自小米官方字库包，且必须匹配固定的 SHA-256 校验值。
//
// 字体文件不纳入代码库：MiSans 许可协议允许随应用嵌入，但禁止单独分发。
// 原字库包体积较大，因此通过 HTTP Range 请求仅按需拉取所需条目并保存到用户缓存目录，
// 供后续运行复用。
//
//	go run ./tools/fonts
//
// 每次运行都会基于当前代码中的文本重新裁剪字体；裁剪依赖 HarfBuzz 的 hb-subset。
// 生成的字体文件已由 Git 忽略。
package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const source = "https://hyperos.mi.com/font-download/MiSans.zip"

// faces 定义所需的字体条目及其 SHA-256 校验值。
var faces = []struct{ name, sum string }{
	{"MiSans-Regular.ttf", "9c120f0a849bc0aa5048daae2a3c0f6eecd828b5b33fce682a9622833f5feea6"},
	{"MiSans-Medium.ttf", "b03e98374e971594b0b7a9706d0704241f76e1b88556cdda79c5039ef8a638d1"},
	{"MiSans-Semibold.ttf", "77c23f31ae124867778344970155a0c8d34a89897dedaab81aeee82ff00a4ce6"},
}

var client = &http.Client{Timeout: 5 * time.Minute}

func main() {
	cache, err := os.UserCacheDir()
	if err == nil {
		err = run(root(), filepath.Join(cache, "power-meter", "MiSans"))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "fonts:", err)
		os.Exit(1)
	}
}

// run 在 cache 中保留完整字体文件（缺失时自动拉取），并按 root 下代码中的文本
// 裁剪后写入 root/internal/fonts/misans。
func run(root, cache string) error {
	var missing []int
	for i, f := range faces {
		if stored(filepath.Join(cache, f.name)) != f.sum {
			missing = append(missing, i)
		}
	}
	if len(missing) > 0 {
		if err := fetch(cache, missing); err != nil {
			return err
		}
	}
	text, err := characters(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "internal", "fonts")
	chars := filepath.Join(dir, charactersFile)
	if err := writeFile(chars, []byte(text)); err != nil {
		return err
	}
	for _, f := range faces {
		if err := subset(filepath.Join(cache, f.name), chars, filepath.Join(dir, "misans", f.name)); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return nil
}

func fetch(dir string, missing []int) error {
	pkg, err := openRemote(source)
	if err != nil {
		return err
	}
	for _, i := range missing {
		f := faces[i]
		data, err := pkg.extract("ttf/" + f.name)
		if err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
		if got := sum(data); got != f.sum {
			return fmt.Errorf("%s has SHA-256 %s, want %s: the package changed", f.name, got, f.sum)
		}
		if err := writeFile(filepath.Join(dir, f.name), data); err != nil {
			return err
		}
		fmt.Println("fetched", f.name)
	}
	return nil
}

// stored 返回字体文件的 SHA-256 校验值；文件不存在时返回 ""。
func stored(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return sum(data)
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// writeFile 用 data 替换 path；若内容已一致则跳过写入。
func writeFile(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// remote 表示服务端上的字库压缩包，通过 Range 请求按片段读取。
type remote struct {
	url  string
	size int64
	zip  *zip.Reader
}

// openRemote 读取压缩包目录。文件总大小取自单字节 Range 请求的 Content-Range，
// 而非 HEAD 请求：部分 CDN 边缘节点响应 HEAD 时不返回长度。
func openRemote(url string) (*remote, error) {
	_, header, err := fetchRange(url, "bytes=-1", 16)
	if err != nil {
		return nil, err
	}
	cr := header.Get("Content-Range")
	i := strings.LastIndexByte(cr, '/')
	size := int64(-1)
	if i >= 0 {
		size, _ = strconv.ParseInt(cr[i+1:], 10, 64)
	}
	if size <= 0 {
		return nil, fmt.Errorf("GET %s with a range: no size in Content-Range %q", url, cr)
	}
	r := &remote{url: url, size: size}
	r.zip, err = zip.NewReader(r, r.size)
	return r, err
}

// ReadAt 读取指定范围；zip.NewReader 仅用它来读取压缩包中央目录。
func (r *remote) ReadAt(p []byte, off int64) (int, error) {
	if off >= r.size {
		return 0, io.EOF
	}
	end := min(off+int64(len(p)), r.size)
	data, err := r.get(off, end-off)
	n := copy(p, data)
	if err == nil && n < len(p) {
		err = io.EOF
	}
	return n, err
}

func (r *remote) get(off, n int64) ([]byte, error) {
	data, _, err := fetchRange(r.url, "bytes="+strconv.FormatInt(off, 10)+"-"+strconv.FormatInt(off+n-1, 10), n)
	return data, err
}

// attempts 为单次 Range 请求的重试次数：CDN 偶发重置流（HTTP/2 INTERNAL_ERROR）或返回 5xx。
const attempts = 3

// retryWait 为第二次尝试前的等待时间，第三次尝试时翻倍。
var retryWait = time.Second

// fetchRange 按 spec（Range 请求头值）向 url 请求最多 limit 字节，并返回响应头。
// 遇到网络错误（含响应体中途截断）和 5xx 响应时会重试；除 206 外的其他状态码立即失败。
func fetchRange(url, spec string, limit int64) ([]byte, http.Header, error) {
	var err error
	for i := range attempts {
		if i > 0 {
			time.Sleep(retryWait << (i - 1))
		}
		var data []byte
		var header http.Header
		var transient bool
		data, header, transient, err = fetchOnce(url, spec, limit)
		if err == nil || !transient {
			return data, header, err
		}
	}
	return nil, nil, fmt.Errorf("after %d attempts: %w", attempts, err)
}

func fetchOnce(url, spec string, limit int64) (data []byte, header http.Header, transient bool, err error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, false, err
	}
	req.Header.Set("Range", spec)
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return nil, nil, resp.StatusCode >= 500,
			fmt.Errorf("GET %s with range %s: %s; the server must answer range requests", url, spec, resp.Status)
	}
	if data, err = io.ReadAll(io.LimitReader(resp.Body, limit)); err != nil {
		return nil, nil, true, err
	}
	return data, resp.Header, false, nil
}

// extract 通过单次请求拉取名称以 suffix 结尾的压缩包条目。
func (r *remote) extract(suffix string) ([]byte, error) {
	for _, f := range r.zip.File {
		if len(f.Name) < len(suffix) || f.Name[len(f.Name)-len(suffix):] != suffix {
			continue
		}
		off, err := f.DataOffset()
		if err != nil {
			return nil, err
		}
		raw, err := r.get(off, int64(f.CompressedSize64))
		if err != nil {
			return nil, err
		}
		switch f.Method {
		case zip.Store:
			return raw, nil
		case zip.Deflate:
			return io.ReadAll(flate.NewReader(bytes.NewReader(raw)))
		}
		return nil, fmt.Errorf("compression method %d", f.Method)
	}
	return nil, errors.New("not in the package")
}

func root() string {
	dir, _ := os.Getwd()
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return dir
		}
	}
}
