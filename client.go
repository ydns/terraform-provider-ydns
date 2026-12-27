package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type client struct {
	base, key string
	http      *http.Client
}

type recordInput struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	TTL     int64  `json:"ttl"`
	Content string `json:"content"`
}

type record struct {
	ID     string `json:"id"`
	HostID string `json:"host_id"`
	recordInput
	Inactive bool `json:"inactive"`
}

var errMissing = errors.New("YDNS record not found")

func newClient(endpoint, key string) (*client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("Set endpoint or YDNS_ENDPOINT to the instance origin, e.g. https://ydns.io")
	}
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return nil, errors.New("Use HTTPS for YDNS. HTTP is allowed only on loopback")
	}
	if key == "" || strings.ContainsAny(key, " \t\r\n") {
		return nil, errors.New("Set api_key or YDNS_API_KEY to a regular YDNS API key")
	}
	return &client{
		base: u.Scheme + "://" + u.Host + "/api/v2/zones/",
		key:  key,
		http: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func validID(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\ \t\r\n")
}

func (c *client) request(ctx context.Context, method, zone, id string, input *recordInput) (record, error) {
	var result record
	if !validID(zone) || (method != http.MethodPost && !validID(id)) {
		return result, errors.New("invalid zone or record ID")
	}
	target := c.base + url.PathEscape(zone) + "/records"
	if id != "" {
		target += "/" + url.PathEscape(id)
	}
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return result, fmt.Errorf("encode record: %w", err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return result, fmt.Errorf("prepare request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("User-Agent", "terraform-provider-ydns/"+version)
	req.Header.Set("Accept", "application/json, application/problem+json")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return result, fmt.Errorf("%s YDNS record: %w", method, err)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	closeErr := res.Body.Close()
	if err != nil {
		return result, fmt.Errorf("read YDNS response: %w", err)
	}
	if closeErr != nil {
		return result, fmt.Errorf("close YDNS response: %w", closeErr)
	}
	want := http.StatusOK
	switch method {
	case http.MethodPost:
		want = http.StatusCreated
	case http.MethodDelete:
		want = http.StatusNoContent
	}
	if res.StatusCode != want {
		var problem struct{ Code, Detail, Field, Reason string }
		if err := json.Unmarshal(data, &problem); err != nil || problem.Code == "" {
			return result, fmt.Errorf("%s YDNS record: unexpected HTTP %d", method, res.StatusCode)
		}
		if res.StatusCode == 404 && problem.Code == "record_not_found" {
			return result, errMissing
		}
		msg := problem.Code + ": " + problem.Detail
		if problem.Field != "" {
			msg += fmt.Sprintf(" (%s: %s)", problem.Field, problem.Reason)
		}
		if retry := res.Header.Get("Retry-After"); res.StatusCode == 429 && retry != "" {
			msg += " Retry after " + retry + " seconds."
		}
		return result, fmt.Errorf("%s YDNS record: HTTP %d: %s", method, res.StatusCode, strings.ReplaceAll(msg, c.key, "[redacted]"))
	}
	if method == http.MethodDelete {
		return result, nil
	}
	result.TTL = -1
	if err := json.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("decode YDNS record: %w", err)
	}
	if result.TTL < 0 || !validID(result.ID) || (id != "" && result.ID != id) || result.Name == "" || result.Type == "" || result.Content == "" {
		return result, errors.New("incomplete or mismatched YDNS record")
	}
	return result, nil
}
