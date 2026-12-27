package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/text"
)

// Client is used for every supplier call. Tests may replace it.
var Client = &http.Client{Timeout: 20 * time.Second}

// Request is one call to a supplier's HTTP API, built from the admin's templates.
type Request struct {
	Method      string // GET or POST
	URL         string // template; values are URL-escaped
	ContentType string // form or json
	Body        string // template; values escaped for the content type
	Headers     string // "Name: value" per line
	AuthHeader  string
	AuthValue   string
	Vars        map[string]string
}

// Response is what came back.
type Response struct {
	Status int
	Body   []byte
	JSON   any
}

// Expand replaces {name} with escaped values.
func Expand(tpl string, vars map[string]string, esc func(string) string) string {
	for k, v := range vars {
		tpl = strings.ReplaceAll(tpl, "{"+k+"}", esc(v))
	}
	return tpl
}

func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

// Do sends the request and reads up to 1 MB of the answer.
func Do(ctx context.Context, rq Request) (*Response, error) {
	u := Expand(rq.URL, rq.Vars, url.QueryEscape)
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, errors.New("the address must start with https://")
	}
	var body io.Reader
	ctype := ""
	if rq.Method != "GET" {
		tpl := rq.Body
		if rq.ContentType == "json" {
			if strings.TrimSpace(tpl) == "" {
				tpl = `{"to":"{to}","from":"{from}","text":"{text}","reference":"{ref}"}`
			}
			body, ctype = strings.NewReader(Expand(tpl, rq.Vars, jsonEscape)), "application/json"
		} else {
			if strings.TrimSpace(tpl) == "" {
				tpl = "to={to}&from={from}&text={text}&reference={ref}"
			}
			body, ctype = strings.NewReader(Expand(tpl, rq.Vars, url.QueryEscape)), "application/x-www-form-urlencoded"
		}
	}
	req, err := http.NewRequestWithContext(ctx, rq.Method, u, body)
	if err != nil {
		return nil, fmt.Errorf("bad request: %v", err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", "AnyCallSwitch/0.3")
	for _, line := range strings.Split(rq.Headers, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) != "" {
			req.Header.Set(strings.TrimSpace(k), strings.TrimSpace(Expand(v, rq.Vars, func(s string) string { return s })))
		}
	}
	if rq.AuthHeader != "" && rq.AuthValue != "" {
		req.Header.Set(rq.AuthHeader, rq.AuthValue)
	}
	res, err := Client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Timeout() {
			return nil, errors.New("the supplier did not answer in time")
		}
		return nil, errors.New("could not reach the supplier")
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	out := &Response{Status: res.StatusCode, Body: b}
	var j any
	if json.Unmarshal(b, &j) == nil {
		out.JSON = j
	}
	return out, nil
}

// Path reads a value from JSON by a dot path such as "data.0.id" or "result.iccid".
func Path(doc any, path string) string {
	path = strings.TrimSpace(path)
	if path == "" || doc == nil {
		return ""
	}
	cur := doc
	for _, p := range strings.Split(path, ".") {
		switch t := cur.(type) {
		case map[string]any:
			cur = t[p]
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(t) {
				return ""
			}
			cur = t[i]
		default:
			return ""
		}
	}
	switch t := cur.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

// Snippet is the start of a supplier answer, safe to show staff.
func Snippet(b []byte) string {
	s := strings.TrimSpace(strings.ToValidUTF8(string(b), ""))
	if c := text.Cut(s, 160); len(c) < len(s) {
		s = c + "…"
	}
	return s
}
