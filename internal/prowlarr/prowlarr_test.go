package prowlarr

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// fake is a Prowlarr that keeps lists of records.
type fake struct {
	lists  map[string][]object
	test   func(site object) (int, string)
	writes []string
}

func (f *fake) client(t *testing.T) *Client {
	t.Helper()
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	return New(server.URL, "key")
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	if r.Header.Get("X-Api-Key") != "key" {
		w.WriteHeader(401)
		return
	}
	var body object
	data, _ := io.ReadAll(r.Body)
	json.Unmarshal(data, &body)
	if r.Method != "GET" {
		f.writes = append(f.writes, r.Method+" "+path)
	}
	reply := func(v any) { json.NewEncoder(w).Encode(v) }
	switch {
	case path == "/indexer/bulk":
		tag := body["tags"].([]any)[0].(float64)
		for _, id := range body["ids"].([]any) {
			for _, o := range f.lists["/indexer"] {
				if o["id"] == id {
					list, _ := o["tags"].([]any)
					o["tags"] = append(list, tag)
				}
			}
		}
	case path == "/indexer/test":
		status, text := f.test(body)
		w.WriteHeader(status)
		io.WriteString(w, text)
	case strings.HasSuffix(path, "/schema"):
		reply([]object{
			{"implementation": "Sabnzbd", "implementationName": "SABnzbd", "fields": []any{map[string]any{"name": "host"}}},
			{"implementation": "Http", "implementationName": "Http", "fields": []any{}},
			{"implementation": "FlareSolverr", "implementationName": "FlareSolverr", "fields": []any{}},
		})
	case r.Method == "GET":
		reply(f.lists[path])
	case r.Method == "POST":
		body["id"] = float64(100 + len(f.lists[path]))
		f.lists[path] = append(f.lists[path], body)
		reply(body)
	case r.Method == "PUT":
		list := path[:strings.LastIndex(path, "/")]
		for i, o := range f.lists[list] {
			if o["id"] == body["id"] {
				f.lists[list][i] = body
			}
		}
	}
}

func field(o object, name string) any {
	for _, f := range o["fields"].([]any) {
		if m := f.(map[string]any); m["name"] == name {
			return m["value"]
		}
	}
	return nil
}

func TestSetClientsUpdatesOneAndCreatesTheOther(t *testing.T) {
	f := &fake{lists: map[string][]object{"/downloadclient": {
		{"id": 1.0, "implementation": "QBittorrent", "name": "Mine", "enable": false, "fields": []any{
			map[string]any{"name": "host", "value": "old"}, map[string]any{"name": "category", "value": "keep"}}},
	}}}
	if err := f.client(t).SetClients(Clients{"gluetun", 8082, "pw", "sab"}); err != nil {
		t.Fatal(err)
	}
	list := f.lists["/downloadclient"]
	if len(list) != 2 {
		t.Fatalf("%d clients", len(list))
	}
	q := list[0]
	if field(q, "host") != "gluetun" || field(q, "port") != 8082.0 || field(q, "category") != "keep" || q["name"] != "Mine" || q["enable"] != false {
		t.Errorf("qBittorrent: %v", q)
	}
	if s := list[1]; s["name"] != "SABnzbd" || field(s, "host") != "sabnzbd" || field(s, "apiKey") != "sab" {
		t.Errorf("SABnzbd: %v", s)
	}
}

func TestSetProxiesLeavesTheUsersOwnAlone(t *testing.T) {
	f := &fake{lists: map[string][]object{
		"/tag": {{"id": 7.0, "label": "custom"}},
		"/indexerproxy": {
			{"id": 1.0, "implementation": "Http", "name": "Office", "tags": []any{}, "fields": []any{map[string]any{"name": "host", "value": "proxy.example"}}},
			{"id": 2.0, "implementation": "FlareSolverr", "name": "FlareSolverr", "tags": []any{7.0}, "fields": []any{map[string]any{"name": "host", "value": "http://localhost:8191/"}}},
		},
	}}
	c := f.client(t)
	for range 2 {
		if err := c.SetProxies(); err != nil {
			t.Fatal(err)
		}
	}
	list := f.lists["/indexerproxy"]
	if len(list) != 3 || field(list[0], "host") != "proxy.example" {
		t.Fatalf("got %v", list)
	}
	if solver := list[1]; field(solver, "host") != "http://gluetun:8191/" || !slices.Equal(solver.tags(), []int{7}) {
		t.Errorf("solver: %v", solver)
	}
	if vpn := list[2]; vpn["name"] != "VPN" || len(vpn.tags()) != 1 {
		t.Errorf("vpn: %v", vpn)
	}
}

// A proxy whose only tag was deleted is used by no site.
func TestSetProxiesReplacesTagsThatNoLongerExist(t *testing.T) {
	f := &fake{lists: map[string][]object{
		"/tag": {{"id": 7.0, "label": "custom"}},
		"/indexerproxy": {
			{"id": 1.0, "implementation": "FlareSolverr", "name": "Gone", "tags": []any{3.0}, "fields": []any{}},
			{"id": 2.0, "implementation": "FlareSolverr", "name": "Partly gone", "tags": []any{3.0, 7.0}, "fields": []any{}},
		},
	}}
	c := f.client(t)
	if err := c.SetProxies(); err != nil {
		t.Fatal(err)
	}
	solver, err := c.Tag(SolverTag)
	if err != nil {
		t.Fatal(err)
	}
	list := f.lists["/indexerproxy"]
	if got := list[0].tags(); !slices.Equal(got, []int{solver}) {
		t.Errorf("gone: %v, want [%d]", got, solver)
	}
	if got := list[1].tags(); !slices.Equal(got, []int{7}) {
		t.Errorf("partly gone: %v", got)
	}
}

func sites() map[string][]object {
	return map[string][]object{
		"/tag": {{"id": 5.0, "label": "vpn"}, {"id": 6.0, "label": "byparr"}},
		"/indexer": {
			{"id": 1.0, "name": "A", "protocol": "torrent", "enable": true, "tags": []any{}},
			{"id": 2.0, "name": "B", "protocol": "torrent", "enable": true, "tags": []any{5.0}},
			{"id": 3.0, "name": "C", "protocol": "torrent", "enable": false, "tags": []any{}},
			{"id": 4.0, "name": "D", "protocol": "usenet", "enable": true, "tags": []any{}},
		},
	}
}

func TestUseVPNOnlyForEnabledTorrentSites(t *testing.T) {
	f := &fake{lists: sites()}
	c := f.client(t)
	if got, _ := c.SitesOutsideVPN(); !slices.Equal(got, []string{"A"}) {
		t.Errorf("outside: %v", got)
	}
	if got, err := c.UseVPN(); err != nil || !slices.Equal(got, []string{"A"}) {
		t.Errorf("changed %v, %v", got, err)
	}
	if got, _ := c.UseVPN(); len(got) != 0 {
		t.Errorf("changed again: %v", got)
	}
}

func TestOpenBlockedSites(t *testing.T) {
	f := &fake{lists: sites(), test: func(site object) (int, string) {
		if site["name"] == "A" && !slices.Contains(site.tags(), 6) {
			return 400, `[{"errorMessage":"blocked by CloudFlare Protection"}]`
		}
		if site["name"] == "D" {
			return 400, `[{"errorMessage":"wrong API key"}]`
		}
		return 200, "{}"
	}}
	got := map[string]string{}
	if err := f.client(t).OpenBlockedSites(func(r SiteResult) { got[r.Name] = r.Outcome }); err != nil {
		t.Fatal(err)
	}
	if got["A"] != SiteOpened || got["B"] != SiteWorks || got["D"] != SiteFails || len(got) != 3 {
		t.Errorf("got %v", got)
	}
}

func TestTestClientsReadsTheReasonFromARefusal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `[{"id":1,"name":"qBittorrent"},{"id":2,"name":"SABnzbd"}]`)
			return
		}
		w.WriteHeader(400)
		io.WriteString(w, `[{"id":1,"isValid":true,"validationFailures":[]},{"id":2,"isValid":false,"validationFailures":[{"errorMessage":"Unable to connect"}]}]`)
	}))
	defer server.Close()
	got, err := New(server.URL, "key").TestClients()
	if err != nil || len(got) != 2 || !got[0].OK || got[1] != (ClientResult{"SABnzbd", false, "Unable to connect"}) {
		t.Errorf("got %+v, %v", got, err)
	}
}
