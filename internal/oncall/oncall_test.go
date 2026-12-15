package oncall

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewAndCurrentOnCallFCB(t *testing.T) {
	var gotPath, gotAdmin, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAdmin = r.Header.Get("X-Admin-Token")
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":{"source":"rotation","activeDevices":[{"id":"dev-1","name":"Alice Phone","owner":"alice","ownerId":"sub-1"}],"currentShift":{"device":{"id":"dev-2","owner":"bob"}}}}`))
	}))
	defer srv.Close()

	client, err := New(srv.URL, "secret-token", srv.Client())
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if !strings.HasSuffix(client.URL, "/api/status") {
		t.Fatalf("normalized url = %q", client.URL)
	}
	info, err := client.CurrentOnCall(context.Background())
	if err != nil {
		t.Fatalf("current on call: %v", err)
	}
	if info.Assignee != "alice" || info.Source != "rotation" || gotPath != "/api/status" || gotAdmin != "secret-token" || gotAuth != "Bearer secret-token" {
		t.Fatalf("info=%+v path=%q admin=%q auth=%q", info, gotPath, gotAdmin, gotAuth)
	}
}

func TestCurrentOnCallPayloadShapes(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		assignee string
		source   string
	}{
		{"nested active ownerId", `{"status":{"activeDevices":[{"ownerId":"sub-42"}]}}`, "sub-42", "active-device"},
		{"nested shift name", `{"status":{"currentShift":{"device":{"name":"Carol Phone"}}}}`, "Carol Phone", "shift"},
		{"nested shift id", `{"status":{"currentShift":{"device":{"id":"dev-9"}}}}`, "dev-9", "shift"},
		{"direct active", `{"activeDevices":[{"owner":"dave"}],"source":"override"}`, "dave", "override"},
		{"direct shift", `{"currentShift":{"device":{"owner":"erin"}},"source":"static"}`, "erin", "static"},
		{"doctor user", `{"user":"frank","source":"schedule"}`, "frank", "schedule"},
		{"status user", `{"status":{"user":"gina"}}`, "gina", "provider"},
		{"generic assignee", `{"assignee":"henry"}`, "henry", "provider"},
		{"generic principal", `{"principal":"iris"}`, "iris", "provider"},
		{"generic owner", `{"owner":"jack"}`, "jack", "provider"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			client, err := New(srv.URL+"/custom/oncall", "", srv.Client())
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			if client.URL != srv.URL+"/custom/oncall" {
				t.Fatalf("url = %q", client.URL)
			}
			info, err := client.CurrentOnCall(context.Background())
			if err != nil {
				t.Fatalf("current: %v", err)
			}
			if info.Assignee != tc.assignee || info.Source != tc.source {
				t.Fatalf("info = %+v, want %s/%s", info, tc.assignee, tc.source)
			}
		})
	}
}

func TestCurrentOnCallErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := New("", "", nil); err == nil {
		t.Fatal("empty url should fail")
	}
	if _, err := New("://bad", "", nil); err == nil {
		t.Fatal("malformed url should fail")
	}
	if _, err := New("ftp://host", "", nil); err == nil {
		t.Fatal("unsupported scheme should fail")
	}
	if c, err := New("http://example.test/", "", nil); err != nil || c.HTTPClient == nil {
		t.Fatalf("default client = %+v, %v", c, err)
	}

	status := http.StatusInternalServerError
	body := `{"status":{"activeDevices":[]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	client, err := New(srv.URL, "", srv.Client())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := client.CurrentOnCall(ctx); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("http error = %v", err)
	}
	status = http.StatusOK
	if _, err := client.CurrentOnCall(ctx); err == nil || !strings.Contains(err.Error(), "no current on-caller") {
		t.Fatalf("empty error = %v", err)
	}
	body = `{`
	if _, err := client.CurrentOnCall(ctx); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("decode error = %v", err)
	}
	// Cancelled context exercises request failure.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := client.CurrentOnCall(cctx); err == nil {
		t.Fatal("cancelled context should fail")
	}
}
