// Package prowlarr configures Prowlarr through its API: the download clients
// it sends to, the proxies it searches through, and the tags that say which
// site uses which proxy.
package prowlarr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Client talks to one Prowlarr.
type Client struct {
	URL, Key string
	HTTP     *http.Client
}

// New returns a client for the Prowlarr at url.
func New(url, key string) *Client {
	return &Client{URL: url, Key: key, HTTP: &http.Client{Timeout: 150 * time.Second}}
}

// object is one of Prowlarr's records. It is kept whole, so that writing it
// back changes nothing but what was meant.
type object map[string]any

func (o object) id() int {
	n, _ := o["id"].(float64)
	return int(n)
}

func (o object) text(key string) string {
	s, _ := o[key].(string)
	return s
}

func (o object) enabled() bool {
	b, _ := o["enable"].(bool)
	return b
}

func (o object) tags() []int {
	var out []int
	list, _ := o["tags"].([]any)
	for _, t := range list {
		if n, ok := t.(float64); ok {
			out = append(out, int(n))
		}
	}
	return out
}

func (o object) setField(name string, value any) {
	fields, _ := o["fields"].([]any)
	for _, f := range fields {
		if m, ok := f.(map[string]any); ok && m["name"] == name {
			m["value"] = value
			return
		}
	}
	o["fields"] = append(fields, map[string]any{"name": name, "value": value})
}

// StatusError is an answer other than success.
type StatusError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("Prowlarr answered %s %s with status %d", e.Method, e.Path, e.Status)
}

func (c *Client) call(method, path string, body, into any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, c.URL+"/api/v1"+path, reader)
	if err != nil {
		return err
	}
	request.Header.Set("X-Api-Key", c.Key)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.HTTP.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		return &StatusError{method, path, response.StatusCode, string(data)}
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(data, into)
}

// Ready reports whether Prowlarr answers with this key.
func (c *Client) Ready() bool {
	quick := *c
	quick.HTTP = &http.Client{Timeout: 5 * time.Second}
	return quick.call("GET", "/system/status", nil, nil) == nil
}

// Tag returns the id of the tag called label, creating it if needed.
func (c *Client) Tag(label string) (int, error) {
	var tags []object
	if err := c.call("GET", "/tag", nil, &tags); err != nil {
		return 0, err
	}
	for _, t := range tags {
		if strings.EqualFold(t.text("label"), label) {
			return t.id(), nil
		}
	}
	created := object{}
	err := c.call("POST", "/tag", object{"label": label}, &created)
	return created.id(), err
}

func (c *Client) tagIDs() ([]int, error) {
	var tags []object
	err := c.call("GET", "/tag", nil, &tags)
	var ids []int
	for _, t := range tags {
		ids = append(ids, t.id())
	}
	return ids, err
}

// ensure sets fields on every record of one kind, or creates the record. When
// name is given, only a record with that name counts: another one of the same
// kind is the user's own.
func (c *Client) ensure(path, implementation, name string, tags []int, fields map[string]any) error {
	var existing []object
	if err := c.call("GET", path, nil, &existing); err != nil {
		return err
	}
	var known []int
	if len(tags) > 0 {
		var err error
		if known, err = c.tagIDs(); err != nil {
			return err
		}
	}
	found := false
	for _, o := range existing {
		if o.text("implementation") != implementation || (name != "" && o.text("name") != name) {
			continue
		}
		found = true
		for k, v := range fields {
			o.setField(k, v)
		}
		if len(tags) > 0 {
			// A record can still carry a tag that was deleted, which no site has.
			kept := slices.DeleteFunc(o.tags(), func(n int) bool { return !slices.Contains(known, n) })
			// The stack's own proxy always carries its tag. One the user may have
			// retagged only gets a tag when it has none, and so would do nothing.
			if name != "" || len(kept) == 0 {
				kept = append(kept, without(tags, kept)...)
			}
			o["tags"] = kept
		}
		if err := c.call("PUT", fmt.Sprintf("%s/%d?forceSave=true", path, o.id()), o, nil); err != nil {
			return err
		}
	}
	if found {
		return nil
	}
	var schemas []object
	if err := c.call("GET", path+"/schema", nil, &schemas); err != nil {
		return err
	}
	for _, o := range schemas {
		if o.text("implementation") != implementation {
			continue
		}
		o["name"] = name
		if name == "" {
			o["name"] = o.text("implementationName")
		}
		o["enable"] = true
		o["tags"] = append([]int{}, tags...)
		for k, v := range fields {
			o.setField(k, v)
		}
		return c.call("POST", path+"?forceSave=true", o, nil)
	}
	return fmt.Errorf("this Prowlarr doesn't know %s", implementation)
}

func without(a, b []int) []int {
	return slices.DeleteFunc(slices.Clone(a), func(n int) bool { return slices.Contains(b, n) })
}

// Clients states where the download clients are.
type Clients struct {
	QBittorrentHost     string
	QBittorrentPort     int
	QBittorrentPassword string
	SABnzbdKey          string
}

// SetClients connects Prowlarr to both download clients.
func (c *Client) SetClients(s Clients) error {
	err := c.ensure("/downloadclient", "QBittorrent", "", nil, map[string]any{
		"host": s.QBittorrentHost, "port": s.QBittorrentPort, "username": "admin", "password": s.QBittorrentPassword,
	})
	if err != nil {
		return err
	}
	return c.ensure("/downloadclient", "Sabnzbd", "", nil, map[string]any{
		"host": "sabnzbd", "port": 8080, "apiKey": s.SABnzbdKey,
	})
}

// The tags that send a site's searches through a proxy.
const (
	VPNTag    = "vpn"
	SolverTag = "byparr"
)

// SetProxies connects Prowlarr to the tunnel, and to the program that opens
// sites guarded by Cloudflare, which is behind the tunnel too.
func (c *Client) SetProxies() error {
	vpn, err := c.Tag(VPNTag)
	if err != nil {
		return err
	}
	if err := c.ensure("/indexerproxy", "Http", "VPN", []int{vpn}, map[string]any{"host": "gluetun", "port": 8888}); err != nil {
		return err
	}
	solver, err := c.Tag(SolverTag)
	if err != nil {
		return err
	}
	return c.ensure("/indexerproxy", "FlareSolverr", "", []int{solver}, map[string]any{"host": "http://gluetun:8191/"})
}

func (c *Client) indexers() ([]object, error) {
	var all []object
	err := c.call("GET", "/indexer", nil, &all)
	return slices.DeleteFunc(all, func(o object) bool { return !o.enabled() }), err
}

func names(list []object) []string {
	var out []string
	for _, o := range list {
		out = append(out, o.text("name"))
	}
	return out
}

func (c *Client) untagged() ([]object, int, error) {
	tag, err := c.Tag(VPNTag)
	if err != nil {
		return nil, 0, err
	}
	all, err := c.indexers()
	return slices.DeleteFunc(all, func(o object) bool {
		return o.text("protocol") != "torrent" || slices.Contains(o.tags(), tag)
	}), tag, err
}

// TorrentSites names the enabled torrent sites.
func (c *Client) TorrentSites() ([]string, error) {
	all, err := c.indexers()
	return names(slices.DeleteFunc(all, func(o object) bool { return o.text("protocol") != "torrent" })), err
}

// SitesOutsideVPN names the enabled torrent sites whose searches do not use
// the tunnel.
func (c *Client) SitesOutsideVPN() ([]string, error) {
	list, _, err := c.untagged()
	return names(list), err
}

// UseVPN sends every enabled torrent site's searches through the tunnel, and
// names the ones it changed.
func (c *Client) UseVPN() ([]string, error) {
	list, tag, err := c.untagged()
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return names(list), c.addTag(tag, list)
}

func (c *Client) addTag(tag int, list []object) error {
	var ids []int
	for _, o := range list {
		ids = append(ids, o.id())
	}
	return c.call("PUT", "/indexer/bulk", object{"ids": ids, "tags": []int{tag}, "applyTags": "add"}, nil)
}

// SiteResult is how a site did when tested.
type SiteResult struct {
	Name string
	// Outcome is one of the constants below.
	Outcome string
}

const (
	SiteWorks   = "works"
	SiteOpened  = "works now, by checking the browser first"
	SiteBlocked = "still blocked by Cloudflare"
	SiteFails   = "doesn't work, and Cloudflare isn't the reason"
)

// OpenBlockedSites tests every enabled site, and gives the ones Cloudflare
// blocks the solver's tag. Others are left alone: the solver is slow.
func (c *Client) OpenBlockedSites(report func(SiteResult)) error {
	tag, err := c.Tag(SolverTag)
	if err != nil {
		return err
	}
	all, err := c.indexers()
	if err != nil {
		return err
	}
	for _, site := range all {
		outcome := c.testSite(site)
		if outcome == SiteBlocked && !slices.Contains(site.tags(), tag) {
			if err := c.addTag(tag, []object{site}); err != nil {
				return err
			}
			site["tags"] = append(site.tags(), tag)
			if c.testSite(site) == SiteWorks {
				outcome = SiteOpened
			}
		}
		report(SiteResult{site.text("name"), outcome})
	}
	return nil
}

func (c *Client) testSite(site object) string {
	err := c.call("POST", "/indexer/test", site, nil)
	if err == nil {
		return SiteWorks
	}
	if status, ok := err.(*StatusError); ok && strings.Contains(strings.ToLower(status.Body), "cloudflare") {
		return SiteBlocked
	}
	return SiteFails
}

// ClientResult is Prowlarr's own test of one download client.
type ClientResult struct {
	Name   string
	OK     bool
	Reason string
}

// TestClients has Prowlarr connect to every enabled download client.
func (c *Client) TestClients() ([]ClientResult, error) {
	var clients []object
	if err := c.call("GET", "/downloadclient", nil, &clients); err != nil {
		return nil, err
	}
	var results []struct {
		ID       int  `json:"id"`
		IsValid  bool `json:"isValid"`
		Failures []struct {
			Message string `json:"errorMessage"`
		} `json:"validationFailures"`
	}
	err := c.call("POST", "/downloadclient/testall", nil, &results)
	// The status is 400 when any client fails; the body then says why.
	if status, ok := err.(*StatusError); ok && status.Status == http.StatusBadRequest {
		err = json.Unmarshal([]byte(status.Body), &results)
	}
	if err != nil {
		return nil, err
	}
	var out []ClientResult
	for _, r := range results {
		result := ClientResult{Name: fmt.Sprintf("download client %d", r.ID), OK: r.IsValid}
		for _, o := range clients {
			if o.id() == r.ID {
				result.Name = o.text("name")
			}
		}
		for _, f := range r.Failures {
			result.Reason = strings.TrimPrefix(result.Reason+"; "+f.Message, "; ")
		}
		out = append(out, result)
	}
	return out, nil
}
