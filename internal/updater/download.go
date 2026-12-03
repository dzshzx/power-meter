package updater

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	progressThrottle      = 250 * time.Millisecond
	perSourceDownloadWait = 5 * time.Minute
	downloadHeaderWait    = 15 * time.Second
)

// Progress 表示当前文件下载进度。
type Progress struct {
	Downloaded  int64
	Total       int64
	Fraction    float32 // [0, 1]；小于 0 表示未知长度
	PercentText string
}

// VerifyFile 流式计算 path 的 SHA-256 并使用常量时间比较核对是否与 wantSHA256 一致。
func VerifyFile(path, wantSHA256 string) error {
	if !IsValidSHA256(wantSHA256) {
		return errors.New("预期 SHA-256 格式无效")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(got), []byte(wantSHA256)) != 1 {
		return fmt.Errorf("SHA-256 不匹配：实际 %s，预期 %s", got, wantSHA256)
	}
	return nil
}

// Download 将 asset 下载到 cacheDir 并校验 SHA-256；若目标缓存已存在且哈希一致则直接复用。
func Download(ctx context.Context, client *http.Client, asset Asset, cacheDir string, onProgress func(Progress)) (string, error) {
	if err := validateAsset("download", &asset); err != nil {
		return "", err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(cacheDir, asset.Name)
	if _, err := os.Stat(target); err == nil {
		if VerifyFile(target, asset.SHA256) == nil {
			if onProgress != nil {
				onProgress(Progress{Downloaded: asset.Size, Total: asset.Size, Fraction: 0.99, PercentText: "99%"})
			}
			return target, nil
		}
		_ = os.Remove(target)
	}
	httpClient := downloadHTTPClient(client)
	var lastErr error
	for _, rawURL := range asset.URLs {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err := downloadFromURL(ctx, httpClient, rawURL, target, asset, onProgress); err == nil {
			return target, nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		return "", errors.New("没有可用的下载源")
	}
	return "", lastErr
}

func downloadHTTPClient(base *http.Client) *http.Client {
	c := HTTPSOnlyClient(base)
	if c.Transport == nil {
		if dt, ok := http.DefaultTransport.(*http.Transport); ok {
			tr := dt.Clone()
			tr.ResponseHeaderTimeout = downloadHeaderWait
			c.Transport = tr
		}
	}
	return c
}

func downloadFromURL(ctx context.Context, client *http.Client, rawURL, target string, asset Asset, onProgress func(Progress)) error {
	if err := CheckHTTPSURL(rawURL); err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, perSourceDownloadWait)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return errors.New("下载源返回 HTML 错误页")
	}
	if resp.ContentLength > 0 && resp.ContentLength != asset.Size {
		return fmt.Errorf("响应大小不匹配：实际 %d，预期 %d", resp.ContentLength, asset.Size)
	}
	tmp := target + ".download"
	_ = os.Remove(tmp)
	defer func() { _ = os.Remove(tmp) }()
	written, gotHash, err := streamToFile(io.LimitReader(resp.Body, asset.Size+1), tmp, asset.Size, onProgress)
	if err != nil {
		return err
	}
	if written != asset.Size {
		return fmt.Errorf("文件大小不匹配：实际 %d，预期 %d", written, asset.Size)
	}
	if subtle.ConstantTimeCompare([]byte(gotHash), []byte(asset.SHA256)) != 1 {
		return fmt.Errorf("SHA-256 不匹配：实际 %s，预期 %s", gotHash, asset.SHA256)
	}
	_ = os.Remove(target)
	return os.Rename(tmp, target)
}

func streamToFile(src io.Reader, dstPath string, total int64, onProgress func(Progress)) (int64, string, error) {
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	buf := make([]byte, 32*1024)
	var written int64
	var lastReport time.Time
	report := func(force bool) {
		if onProgress == nil {
			return
		}
		now := time.Now()
		if !force && !lastReport.IsZero() && now.Sub(lastReport) < progressThrottle {
			return
		}
		lastReport = now
		onProgress(makeProgress(written, total))
	}
	report(true)
	for {
		n, readErr := src.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				_ = f.Close()
				return written, "", wErr
			}
			_, _ = h.Write(buf[:n])
			written += int64(n)
			report(false)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			return written, "", readErr
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return written, "", err
	}
	if err := f.Close(); err != nil {
		return written, "", err
	}
	report(true)
	return written, hex.EncodeToString(h.Sum(nil)), nil
}

func makeProgress(downloaded, total int64) Progress {
	if total <= 0 {
		return Progress{Downloaded: downloaded, Total: -1, Fraction: -1}
	}
	pct := int(downloaded * 100 / total)
	if pct > 99 {
		pct = 99
	}
	if pct < 0 {
		pct = 0
	}
	frac := float32(downloaded) / float32(total)
	if frac > 0.99 {
		frac = 0.99
	}
	return Progress{
		Downloaded:  downloaded,
		Total:       total,
		Fraction:    frac,
		PercentText: fmt.Sprintf("%d%%", pct),
	}
}
