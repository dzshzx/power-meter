package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 模拟 CDN 边缘节点的响应方式：支持 Range 请求，但 HEAD 不返回长度。
func TestRemoteWithoutHeadLength(t *testing.T) {
	var pkg bytes.Buffer
	w := zip.NewWriter(&pkg)
	files := map[string]string{
		"MiSans/ttf/MiSans-Regular.ttf": strings.Repeat("regular ", 4000),
		"MiSans/ttf/MiSans-Medium.ttf":  "medium",
	}
	for name, body := range files {
		method := zip.Deflate
		if name == "MiSans/ttf/MiSans-Medium.ttf" {
			method = zip.Store
		}
		f, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	ranges := 0
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodHead {
			rw.WriteHeader(http.StatusOK)
			return
		}
		if req.Header.Get("Range") != "" {
			ranges++
		}
		http.ServeContent(rw, req, "MiSans.zip", time.Time{}, bytes.NewReader(pkg.Bytes()))
	}))
	defer srv.Close()

	r, err := openRemote(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if r.size != int64(pkg.Len()) {
		t.Fatalf("size %d, want %d", r.size, pkg.Len())
	}
	for _, name := range []string{"MiSans-Regular.ttf", "MiSans-Medium.ttf"} {
		got, err := r.extract(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := files["MiSans/ttf/"+name]; string(got) != want {
			t.Fatalf("%s: got %d bytes, want %d", name, len(got), len(want))
		}
	}
	if ranges == 0 {
		t.Fatal("no range requests")
	}
}

// 忽略 Range 请求的服务端会被拒绝，避免下载整个压缩包。
func TestRemoteNeedsRanges(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write([]byte("whole file"))
	}))
	defer srv.Close()
	if _, err := openRemote(srv.URL); err == nil || !strings.Contains(err.Error(), "range") {
		t.Fatalf("openRemote: %v", err)
	}
}

// 遇到 CDN 偶发的 5xx 响应时自动重试，4xx 响应则不重试。
func TestRetries(t *testing.T) {
	retryWait = 0
	defer func() { retryWait = time.Second }()
	for _, c := range []struct {
		status   int
		requests int
		ok       bool
	}{
		{http.StatusServiceUnavailable, 2, true},
		{http.StatusNotFound, 1, false},
	} {
		requests := 0
		srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			requests++
			if requests == 1 {
				rw.WriteHeader(c.status)
				return
			}
			http.ServeContent(rw, req, "x", time.Time{}, strings.NewReader("0123456789"))
		}))
		data, _, err := fetchRange(srv.URL, "bytes=2-4", 3)
		srv.Close()
		if requests != c.requests || (err == nil) != c.ok || (c.ok && string(data) != "234") {
			t.Errorf("first answer %d: %d requests, data %q, err %v", c.status, requests, data, err)
		}
	}
}

// 所有重试均失败时返回明确错误。
func TestRetriesGiveUp(t *testing.T) {
	retryWait = 0
	defer func() { retryWait = time.Second }()
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		requests++
		rw.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	if _, _, err := fetchRange(srv.URL, "bytes=0-1", 2); err == nil || requests != attempts || !strings.Contains(err.Error(), "attempts") {
		t.Fatalf("%d requests, err %v", requests, err)
	}
}
