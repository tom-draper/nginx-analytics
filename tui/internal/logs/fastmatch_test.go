package logs

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/tom-draper/nginx-analytics/tui/internal/logs/nginx"
)

const combinedFormat = `$remote_addr - $remote_user [$time_local] "$request" $status $body_bytes_sent "$http_referer" "$http_user_agent"`

var fastMatchFormats = []string{
	combinedFormat,
	`$remote_addr - $remote_user [$time_local] "$request" $status $body_bytes_sent "$http_referer" "$http_user_agent" $request_time $upstream_response_time`,
	`$time_iso8601 $remote_addr "$request_method $request_uri $server_protocol" $status $bytes_sent "$http_user_agent" $host`,
	`[$time_local] $remote_addr $status "$request" $unknown_var`,
}

var fastMatchLines = []string{
	`192.168.1.1 - - [10/Oct/2023:13:55:36 +0000] "GET /index.html HTTP/1.1" 200 1234 "https://example.com/" "Mozilla/5.0 (X11; Linux x86_64)"`,
	`::1 - bob [01/Jan/2024:00:00:00 -0700] "POST /api?q=\"x\" HTTP/2.0" 404 0 "-" "curl/8.0"`,
	`1.2.3.4 - - [10/Oct/2023:13:55:36 +0000] "GET /a"b HTTP/1.1" 200 1 "-" "x"`,
	`1.2.3.4 - - [10/Oct/2023:13:55:36 +0000] "GET /a b HTTP/1.1" 200 1 "-" "x"`,
	`1.2.3.4 - - [10/Oct/2023:13:55:36 +0000] "GET / HTTP/1.1"x" 200 1 "-" "x"`,
	`1.2.3.4 - - [10/Oct/2023:13:55:36 +0000] "-" 400 0 "-" "-"`,
	`1.2.3.4 - - [10/Oct/2023:13:55:36 +0000] "GET / HTTP/1.1" 2000 1 "-" "x"`,
	`1.2.3.4 - - [10/Oct/2023:13:55:36 +0000] "GET / HTTP/1.1" 200 1 "" ""`,
	`1.2.3.4 - - [10/Oct/2023:13:55:36 +0000] "GET / HTTP/1.1" 200 1 "-" "x" 0.003 0.002`,
	`1.2.3.4 - - [10/Oct/2023:13:55:36 +0000] "GET / HTTP/1.1" 200 1 "-" "x" 0.003 - trailing`,
	`2024-01-01T00:00:00+00:00 10.0.0.1 "GET /x HTTP/1.1" 301 99 "UA x" example.com`,
	`2024-01-01T00:00:00+00:00 10.0.0.1 "GET /x HTTP/1.1" 301 99 "UA \"q\"" example.com`,
	`[10/Oct/2023:13:55:36 +0000] 1.2.3.4 200 "GET / HTTP/1.1" extra`,
	`[10/Oct/2023:13:55:36 +0000] 1.2.3.4 200 "GET / HTTP/1.1"`,
	`1.2.3.4 - - [10/Oct/2023:13:55:36 +0000] "GET /ü HTTP/1.1" 200 1 "-" "\xff\xfe"`,
	``,
	`garbage`,
}

func TestFastMatcherMatchesRegex(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	const alphabet = ` "[]-0123456789./aGT`

	for _, format := range fastMatchFormats {
		cf, err := buildLogRegex(format)
		if err != nil {
			t.Fatalf("buildLogRegex(%q): %v", format, err)
		}
		if cf.fast == nil {
			t.Fatalf("no fast matcher for %q", format)
		}
		if want := cf.regex.NumSubexp(); cf.fast.groups != want {
			t.Fatalf("groups = %d, regex has %d", cf.fast.groups, want)
		}

		lines := slices.Clone(fastMatchLines)
		var valid []string
		for _, line := range fastMatchLines {
			if cf.regex.MatchString(line) {
				valid = append(valid, line)
			}
		}
		if len(valid) == 0 {
			t.Fatalf("no sample lines match %q", format)
		}
		// Mutate matching lines to probe edge cases around delimiters.
		for range 20000 {
			b := []byte(valid[rng.IntN(len(valid))])
			for range 1 + rng.IntN(3) {
				i := rng.IntN(len(b))
				switch rng.IntN(3) {
				case 0:
					b[i] = alphabet[rng.IntN(len(alphabet))]
				case 1:
					b = append(b[:i], b[i+1:]...)
				default:
					b = slices.Insert(b, i, alphabet[rng.IntN(len(alphabet))])
				}
			}
			lines = append(lines, string(b))
		}

		buf := make([]string, cf.fast.groups+1)
		for _, line := range lines {
			want := cf.regex.FindStringSubmatch(line)
			if !cf.fast.match(line, buf) {
				continue // falls back to the regex, so any answer is fine
			}
			if want == nil {
				t.Fatalf("format %q line %q: fast matched, regex did not", format, line)
			}
			if !slices.Equal(buf, want) {
				t.Fatalf("format %q line %q:\nfast  %q\nregex %q", format, line, buf, want)
			}
		}
	}
}

func TestFastMatcherHandlesCommonLines(t *testing.T) {
	cf, _ := buildLogRegex(combinedFormat)
	buf := make([]string, cf.fast.groups+1)
	for _, line := range fastMatchLines[:2] {
		if !cf.fast.match(line, buf) {
			t.Errorf("fast matcher rejected %q", line)
		}
	}
}

func TestParseNginxLogsParallelKeepsOrder(t *testing.T) {
	lines := make([]string, 3*minParseChunk+7)
	for i := range lines {
		if i%11 == 0 {
			lines[i] = "garbage"
			continue
		}
		lines[i] = fmt.Sprintf(`10.0.%d.%d - - [10/Oct/2023:13:55:36 +0000] "GET /p/%d HTTP/1.1" 200 %d "-" "ua"`, i/256%256, i%256, i, i)
	}

	got := ParseNginxLogs(lines, combinedFormat)
	want := make([]nginx.NGINXLog, len(lines))
	want = want[:parseChunk(lines, getCompiledFormat(combinedFormat), want)]
	if len(got) != len(want) {
		t.Fatalf("got %d logs, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i].Path != want[i].Path || *got[i].ResponseSize != *want[i].ResponseSize {
			t.Fatalf("log %d: got %s, want %s", i, got[i].Path, want[i].Path)
		}
	}
}
