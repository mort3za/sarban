package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestFindChat(t *testing.T) {
	tap := `{"update_id":1,"callback_query":{"id":"1","data":"x"}}`
	group := `{"update_id":2,"message":{"message_id":1,"text":"hello","chat":{"id":-5,"type":"group"}}}`
	private := `{"update_id":3,"message":{"message_id":2,"text":"hello","chat":{"id":42,"type":"private"}}}`
	for name, c := range map[string]struct {
		answers []string // one per call; the last one repeats
		want    string
	}{
		"message is there":         {[]string{private}, "42"},
		"message comes later":      {[]string{tap, tap + "," + private}, "42"},
		"only taps and group chat": {[]string{tap + "," + group}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var p struct {
					Allowed []string `json:"allowed_updates"`
				}
				if err := json.NewDecoder(r.Body).Decode(&p); err != nil || !slices.Contains(p.Allowed, "message") {
					t.Errorf("the call does not ask for messages: %v %v", p, err)
				}
				io.WriteString(w, `{"ok":true,"result":[`+c.answers[min(calls, len(c.answers)-1)]+`]}`)
				calls++
			}))
			defer srv.Close()
			got, err := Telegram{srv.URL, "token"}.findChat(context.Background(), 1500*time.Millisecond)
			if got != c.want || (err != nil) != (c.want == "") {
				t.Errorf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestMarkdownHTML(t *testing.T) {
	for name, c := range map[string]struct {
		in    string
		limit int
		want  string
	}{
		"code block":           {"Run:\n\n```bash\n# Stop **it**\nopen \"a & b\"\n```\nDone", 500, "Run:\n\n<pre><code class=\"language-bash\"># Stop **it**\nopen &#34;a &amp; b&#34;</code></pre>\nDone"},
		"no language":          {"```\na < b\n```", 500, "<pre><code>a &lt; b</code></pre>"},
		"longer fence":         {"````md\n```\nx\n```\n````", 500, "<pre><code class=\"language-md\">```\nx\n```</code></pre>"},
		"the limit cuts it":    {"```bash\n123456789\n```", 14, "<pre><code class=\"language-bash\">12345…</code></pre>"},
		"bold and inline code": {"**Use `a**b` now**, `x<y`", 500, "<b>Use <code>a**b</code> now</b>, <code>x&lt;y</code>"},
		"not Markdown":         {"2 ** 3 ** 4 `open <b>", 500, "2 ** 3 ** 4 `open &lt;b&gt;"},
	} {
		if got := markdownHTML(c.in, c.limit); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}

func TestSplitMarkdown(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		want []string
	}{
		"short":            {"one\ntwo", []string{"one\ntwo"}},
		"line ends":        {"12345678\n12345678\nabc", []string{"12345678", "12345678\nabc"}},
		"long line":        {"1234567890123456789", []string{"123456789012345", "6789"}},
		"code block":       {"```go\n12345\n67890\n```\nend", []string{"```go\n12345", "```go\n67890\n```", "end"}},
		"not only a fence": {"```\n1234567890\n```", []string{"```\n1234567890\n```"}},
	} {
		if got := splitMarkdown(c.in, 15); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}
