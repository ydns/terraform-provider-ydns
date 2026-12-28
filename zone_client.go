package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/idna"
)

type zoneCreate struct {
	Name      string   `json:"name"`
	Mode      string   `json:"mode"`
	Primaries []string `json:"primaries,omitempty"`
}

type zone struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Mode         string `json:"mode"`
	Role         string `json:"role"`
	Status       string `json:"status"`
	DNSSEC       *bool  `json:"dnssec"`
	AuditEnabled *bool  `json:"audit_enabled"`
	Public       *bool  `json:"public"`
}

func (z zone) validate(id string) error {
	if !validID(z.ID) || (id != "" && z.ID != id) || z.Name == "" || (z.Mode != "primary" && z.Mode != "secondary") || z.Role == "" || z.Status == "" || z.DNSSEC == nil || z.Public == nil || z.AuditEnabled == nil {
		return errors.New("incomplete or mismatched YDNS zone")
	}
	return nil
}

func (c *client) zoneRequest(ctx context.Context, method, id string, input any) (zone, error) {
	var z zone
	target := c.base
	if method != http.MethodPost {
		if !validID(id) {
			return z, errors.New("invalid zone ID")
		}
		target += "/" + url.PathEscape(id)
	}
	if err := c.do(ctx, method, target, input, &z); err != nil || method == http.MethodDelete {
		return z, err
	}
	return z, z.validate(id)
}

func canonicalZoneName(name string) (string, error) {
	ascii, err := idna.Lookup.ToASCII(strings.TrimSpace(name))
	if err != nil {
		return "", fmt.Errorf("convert zone name: %w", err)
	}
	ascii = strings.TrimSuffix(strings.ToLower(ascii), ".")
	if _, err := netip.ParseAddr(ascii); err == nil || !strings.Contains(ascii, ".") || strings.Contains(ascii, "..") || strings.HasPrefix(ascii, ".") || strings.HasSuffix(ascii, ".") {
		return "", errors.New("provide a domain name such as example.org")
	}
	return ascii, nil
}

// API v2 addresses individual zones by ID. An exact match on the account's
// zone list also works for delegated zones and prevents suffix ambiguities.
func (c *client) zoneByName(ctx context.Context, name string) (zone, error) {
	canonical, err := canonicalZoneName(name)
	if err != nil {
		return zone{}, err
	}
	var zones []zone
	if err := c.do(ctx, http.MethodGet, c.base, nil, &zones); err != nil {
		return zone{}, err
	}
	for _, z := range zones {
		if z.Name == canonical {
			return z, z.validate("")
		}
	}
	return zone{}, fmt.Errorf("no accessible YDNS zone named %q", canonical)
}

func (c *client) resolveZoneID(ctx context.Context, value string) (string, error) {
	if strings.ContainsAny(value, ".。．｡") {
		z, err := c.zoneByName(ctx, value)
		return z.ID, err
	}
	if !validID(value) {
		return "", errors.New("use a domain name or zone ID")
	}
	return value, nil
}
