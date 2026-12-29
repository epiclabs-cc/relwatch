package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"relwatch/internal/store"
)

func TestCheckSummary(t *testing.T) {
	cases := []struct {
		name   string
		counts []checkCount
		want   string
	}{
		{
			"all kinds",
			[]checkCount{{"project(s)", 1, 1}, {"image(s)", 1, 1}, {"feed(s)", 1, 1}},
			"Checked 1 of 1 project(s), 1 of 1 image(s), 1 of 1 feed(s)",
		},
		{
			"projects only",
			[]checkCount{{"project(s)", 3, 3}, {"image(s)", 0, 0}, {"feed(s)", 0, 0}},
			"Checked 3 of 3 project(s)",
		},
		{
			"empty arguments",
			nil,
			"Checked nothing",
		},
		{
			"feeds only",
			[]checkCount{{"project(s)", 0, 0}, {"image(s)", 0, 0}, {"feed(s)", 2, 2}},
			"Checked 2 of 2 feed(s)",
		},
		{
			"partial failure",
			[]checkCount{{"project(s)", 2, 3}, {"image(s)", 0, 1}, {"feed(s)", 0, 0}},
			"Checked 2 of 3 project(s), 0 of 1 image(s)",
		},
		{
			"nothing tracked",
			[]checkCount{{"project(s)", 0, 0}, {"image(s)", 0, 0}, {"feed(s)", 0, 0}},
			"Checked nothing",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := checkSummary(tc.counts...); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCheckAllSummary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			_, _ = io.WriteString(w, `{"version":"1.22.0"}`)
		case "/api/v1/repos/org/ok/releases":
			_, _ = io.WriteString(w, `[]`)
		case "/v2/one/tags/list", "/v2/two/tags/list":
			_, _ = io.WriteString(w, `{"tags":[]}`)
		case "/one", "/two", "/three":
			_, _ = io.WriteString(w, atomFeed("v1"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, name := range []string{"ok", "missing"} {
		if _, err := st.AddProject(name, "gitea", "org/"+name, srv.URL); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"one", "two", "missing"} {
		if _, err := st.AddContainerImage(name, srv.Listener.Addr().String(), name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"one", "two", "three", "missing"} {
		if _, err := st.AddFeed(name, srv.URL+"/"+name); err != nil {
			t.Fatal(err)
		}
	}

	var out, errOut strings.Builder
	opts := &options{registryScheme: "http"}
	if _, err := checkAll(t.Context(), opts, st, "", "", false, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	const want = "Checked 1 of 2 project(s), 2 of 3 image(s), 3 of 4 feed(s)\n"
	if got := out.String(); got != want {
		t.Fatalf("got %q, want %q\nstderr: %s", got, want, errOut.String())
	}
	for _, kind := range []string{"project", "image", "feed"} {
		if !strings.Contains(errOut.String(), kind+` "missing"`) {
			t.Errorf("missing %s poll error in %q", kind, errOut.String())
		}
	}
}
