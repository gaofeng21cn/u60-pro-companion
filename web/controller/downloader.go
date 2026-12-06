package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type routeCandidate struct {
	route  string
	target string
	client *http.Client
}

func validHTTPSURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil || len(s) > 1024 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.ContainsAny(s, "\r\n\x00 ") {
		return false
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()) {
		return false
	}
	return true
}

func validHTTPSBase(s string) bool {
	return validHTTPSURL(s)
}

func httpsRedirectCheck(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("重定向次数过多")
	}
	if !validHTTPSURL(req.URL.String()) {
		return errors.New("重定向目标必须为合法的公开 HTTPS 地址")
	}
	return nil
}

func (a *App) directHTTPClient(timeout time.Duration) *http.Client {
	if a.updateDirectHTTP != nil {
		return a.updateDirectHTTP
	}
	return &http.Client{Timeout: timeout, CheckRedirect: httpsRedirectCheck}
}

func (a *App) mihomoProxyHTTPClient(timeout time.Duration) *http.Client {
	if a.updateProxyHTTP != nil {
		return a.updateProxyHTTP
	}
	_, root, err := a.config()
	if err != nil {
		return nil
	}
	port := number(nstr(root, "mixed-port"))
	if port <= 0 {
		port = number(nstr(root, "port"))
	}
	if port <= 0 || port > 65535 {
		return nil
	}
	if _, err := a.api("GET", "/configs", nil); err != nil {
		return nil
	}
	localProxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: httpsRedirectCheck,
		Transport: &http.Transport{
			Proxy: func(_ *http.Request) (*url.URL, error) {
				return localProxy, nil
			},
		},
	}
}

func (a *App) manifestRoutes(cfg UpdateConfig) []routeCandidate {
	routes := []routeCandidate{}
	direct := a.directHTTPClient(20 * time.Second)
	proxy := a.mihomoProxyHTTPClient(25 * time.Second)
	mirrorPath := "/u60/channels/" + cfg.Channel + "/manifest.json"
	if cfg.ManifestURL != "" && validHTTPSURL(cfg.ManifestURL) {
		routes = append(routes, routeCandidate{route: "configured_manifest", target: cfg.ManifestURL, client: direct})
		if proxy != nil {
			routes = append(routes, routeCandidate{route: "local_mihomo", target: cfg.ManifestURL, client: proxy})
		}
		return routes
	}
	if cfg.MirrorBase != "" && validHTTPSBase(cfg.MirrorBase) {
		u := strings.TrimRight(cfg.MirrorBase, "/") + mirrorPath
		routes = append(routes, routeCandidate{route: "edge_mirror", target: u, client: direct})
		if proxy != nil {
			routes = append(routes, routeCandidate{route: "local_mihomo_mirror", target: u, client: proxy})
		}
	}
	return routes
}

func (a *App) artifactRoutes(cfg UpdateConfig, archivePath string, fallbacks []string) []routeCandidate {
	routes := []routeCandidate{}
	direct := a.directHTTPClient(120 * time.Second)
	proxy := a.mihomoProxyHTTPClient(120 * time.Second)
	if cfg.MirrorBase != "" && validHTTPSBase(cfg.MirrorBase) && strings.HasPrefix(archivePath, "/u60/") {
		u := strings.TrimRight(cfg.MirrorBase, "/") + archivePath
		routes = append(routes, routeCandidate{route: "edge_mirror", target: u, client: direct})
	}
	if proxy != nil {
		for _, fb := range fallbacks {
			if validHTTPSURL(fb) {
				routes = append(routes, routeCandidate{route: "local_mihomo", target: fb, client: proxy})
			}
		}
		if cfg.MirrorBase != "" && validHTTPSBase(cfg.MirrorBase) && strings.HasPrefix(archivePath, "/u60/") {
			routes = append(routes, routeCandidate{route: "local_mihomo_mirror", target: strings.TrimRight(cfg.MirrorBase, "/") + archivePath, client: proxy})
		}
	}
	for _, fb := range fallbacks {
		if validHTTPSURL(fb) {
			routes = append(routes, routeCandidate{route: "direct_upstream", target: fb, client: direct})
		}
	}
	return routes
}

func fetchConditionalBytes(rc routeCandidate, prevETag string, maxBytes int64) ([]byte, string, bool, error) {
	if !validHTTPSURL(rc.target) {
		return nil, "", false, errors.New("仅允许公开 HTTPS 更新地址")
	}
	req, err := http.NewRequest("GET", rc.target, nil)
	if err != nil {
		return nil, "", false, err
	}
	if prevETag != "" {
		req.Header.Set("If-None-Match", prevETag)
	}
	resp, err := rc.client.Do(req)
	if err != nil {
		return nil, "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, prevETag, true, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", false, fmt.Errorf("%s 返回 HTTP %d", rc.route, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || int64(len(body)) > maxBytes {
		return nil, "", false, errors.New("清单响应读取失败或超限")
	}
	return body, resp.Header.Get("ETag"), false, nil
}

func downloadFromRoute(rc routeCandidate, partPath string, expectedSize int64) error {
	if !validHTTPSURL(rc.target) {
		return errors.New("仅允许公开 HTTPS 下载地址")
	}
	var offset int64
	if st, err := os.Stat(partPath); err == nil {
		if st.Size() > expectedSize {
			_ = os.Remove(partPath)
		} else {
			offset = st.Size()
		}
	}
	if offset == expectedSize {
		return nil
	}
	req, err := http.NewRequest("GET", rc.target, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := rc.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		_ = os.Remove(partPath)
		return errors.New("断点续传区间失效，已重置分片")
	}
	var f *os.File
	var remain int64
	switch resp.StatusCode {
	case http.StatusPartialContent:
		if offset == 0 {
			return errors.New("未请求分片但收到 206 响应")
		}
		cr := strings.TrimSpace(resp.Header.Get("Content-Range"))
		if cr == "" || !strings.HasPrefix(cr, fmt.Sprintf("bytes %d-", offset)) {
			_ = os.Remove(partPath)
			return errors.New("断点续传 Content-Range 响应不匹配，已重置分片")
		}
		f, err = os.OpenFile(partPath, os.O_WRONLY|os.O_APPEND|syscall.O_NOFOLLOW, 0600)
		remain = expectedSize - offset
	case http.StatusOK:
		f, err = os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, 0600)
		remain = expectedSize
	default:
		return fmt.Errorf("%s 返回 HTTP %d", rc.route, resp.StatusCode)
	}
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(f, io.LimitReader(resp.Body, remain+1))
	syncErr := f.Sync()
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written > remain {
		_ = os.Remove(partPath)
		return errors.New("远端文件体积超出签名声明上限")
	}
	st, err := os.Stat(partPath)
	if err != nil || st.Size() != expectedSize {
		return errors.New("下载字节数未达到完整包大小")
	}
	return nil
}
