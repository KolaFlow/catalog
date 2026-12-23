package surgelog

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"
)

// Surge 官方 Beta 频道数据源。
const URLTGFeed = "https://t.me/s/SurgeTestFlightFeed"

// DefaultClient 返回带超时且遵循环境代理的 HTTP 客户端。
func DefaultClient() *http.Client {
	return &http.Client{
		Timeout: 40 * time.Second,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   20 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
		},
	}
}

// Fetch 抓一个 URL 的文本内容，对 5xx / 网络抖动重试三次。
func Fetch(client *http.Client, url string) (string, error) {
	var lastErr error
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 800 * time.Millisecond)
		}
		text, err := fetchOnce(client, url)
		if err == nil {
			return text, nil
		}
		lastErr = err
	}
	return "", lastErr
}

func fetchOnce(client *http.Client, url string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	// 部分 CDN 与 t.me 对无 UA 的请求返回空壳或 403
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	req.Header.Set("Accept", "text/markdown,text/html,*/*")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s 返回 HTTP %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// FetchBetaSince 从频道最新消息往前翻页，直到覆盖 since（含）为止。
// t.me/s/<channel>?before=<id> 可取更早一页，每页约 20 条。
func FetchBetaSince(client *http.Client, since int) ([]BetaPost, error) {
	seen := map[string]bool{}
	var all []BetaPost
	next := URLTGFeed
	for page := range 20 {
		text, err := Fetch(client, next)
		if err != nil {
			if page == 0 {
				return nil, err
			}
			break
		}
		posts := ParseTelegramFeed(text, 0)
		if len(posts) == 0 {
			break
		}
		minID := -1
		for _, p := range posts {
			if !seen[p.ID] {
				seen[p.ID] = true
				all = append(all, p)
			}
			if id := PostNumber(p.ID); id > 0 && (minID < 0 || id < minID) {
				minID = id
			}
		}
		if minID < 0 || minID <= since {
			break
		}
		next = fmt.Sprintf("%s?before=%d", URLTGFeed, minID)
	}
	return filterSince(all, since), nil
}

// filterSince 只保留编号 >= since 的消息，并按编号倒序（最新在前）。
func filterSince(posts []BetaPost, since int) []BetaPost {
	out := make([]BetaPost, 0, len(posts))
	for _, p := range posts {
		if PostNumber(p.ID) >= since {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		return PostNumber(out[a].ID) > PostNumber(out[b].ID)
	})
	return out
}
