package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Any Call's public Telegram channel, for the "Telegram" tab of the admin's Any Call news window
// (the same news window as on Any Call, for Switch admins). The Switch asks Any
// Call's public updates feed (no key, no customer data) at most once per 8 minutes and keeps the
// answer in memory. The channel picture is fetched here and sent as a data: URL, so the panel's
// Content-Security-Policy stays 'self'.

const anycallUpdatesURL = "https://anycallagency.org/api/public-updates.php?for=switch" // the channel t.me/anycallagnecyofficial

type tgPost struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Date   string `json:"date"`
	URL    string `json:"url"`
	Views  string `json:"views"`
	Pinned bool   `json:"pinned"`
}

type tgFeed struct {
	Channel map[string]string `json:"channel"`
	Items   []tgPost          `json:"items"`
}

// Telegram's own notices ("Channel name was changed to …", "Channel photo updated") are not news.
var tgServiceNote = regexp.MustCompile(`^\s*Channel (name was changed|photo (was )?(updated|changed|removed))`)

var tgCache struct {
	sync.Mutex
	at   time.Time
	feed *tgFeed
}

func fetchTelegramFeed(ctx context.Context) (*tgFeed, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, anycallUpdatesURL, nil)
	req.Header.Set("User-Agent", "AnyCallSwitch")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var raw struct {
		Channel struct {
			Title, Handle, Subscribers, Avatar string
		} `json:"channel"`
		Items []struct {
			Source string `json:"source"`
			tgPost
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&raw); err != nil {
		return nil, err
	}
	handle := strings.TrimPrefix(strings.TrimSpace(raw.Channel.Handle), "@")
	f := &tgFeed{Channel: map[string]string{"title": raw.Channel.Title, "handle": raw.Channel.Handle,
		"subscribers": raw.Channel.Subscribers, "url": ""}, Items: []tgPost{}}
	if handle != "" && !strings.ContainsAny(handle, "/?#") {
		f.Channel["url"] = "https://t.me/" + handle
	}
	f.Channel["avatar"] = fetchAvatar(ctx, raw.Channel.Avatar)
	for _, it := range raw.Items {
		if it.Source != "telegram" || tgServiceNote.MatchString(it.Title+" "+it.Body) {
			continue
		}
		if !strings.HasPrefix(it.URL, "https://t.me/") {
			it.URL = ""
		}
		f.Items = append(f.Items, it.tgPost)
	}
	return f, nil
}

// fetchAvatar returns the channel picture as a data: URL, or "" (the panel then draws initials).
func fetchAvatar(ctx context.Context, src string) string {
	u, err := url.Parse(src)
	if err != nil || u.Scheme != "https" || !(strings.HasSuffix(u.Host, ".telesco.pe") || strings.HasSuffix(u.Host, "t.me")) {
		return ""
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	ct := res.Header.Get("Content-Type")
	if res.StatusCode != 200 || !(ct == "image/jpeg" || ct == "image/png" || ct == "image/webp") {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 300<<10))
	if err != nil || len(b) == 0 || len(b) >= 300<<10 {
		return ""
	}
	return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(b)
}

func (a *API) newsTelegram(w http.ResponseWriter, r *http.Request) {
	tgCache.Lock()
	defer tgCache.Unlock()
	if tgCache.feed == nil || time.Since(tgCache.at) > 8*time.Minute {
		f, err := fetchTelegramFeed(r.Context())
		if err != nil && tgCache.feed == nil {
			fail(w, http.StatusBadGateway, "Could not reach Any Call's Telegram channel. Try again in a few minutes.")
			return
		}
		if err == nil {
			tgCache.feed, tgCache.at = f, time.Now()
		}
	}
	ok(w, tgCache.feed)
}
