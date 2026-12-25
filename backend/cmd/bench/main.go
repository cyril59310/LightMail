// Command bench measures a running LightMail instance against devmail: it
// adds the devmail accounts through the real API, times the initial
// synchronisation, then measures API latencies (p50 / p95). It is a
// development tool and is not included in the production image.
//
// scripts/bench.sh runs it in Docker with the reference limits.
//
//	go run ./cmd/bench -url http://lightmail:8080 -password … -accounts 1 -messages 10000 -ca ca.pem
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

type client struct {
	base string
	http *http.Client
	csrf string
}

func (c *client) do(method, path string, body any, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Origin", c.base)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" && method != http.MethodGet {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		return res.StatusCode, fmt.Errorf("%s %s: %d %s", method, path, res.StatusCode, strings.TrimSpace(string(b)))
	}
	if out != nil {
		return res.StatusCode, json.Unmarshal(b, out)
	}
	return res.StatusCode, nil
}

// timed runs fn n times and returns p50 and p95 in milliseconds.
func timed(n int, fn func(i int) error) (float64, float64) {
	d := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		t := time.Now()
		if err := fn(i); err != nil {
			log.Fatal(err)
		}
		d = append(d, float64(time.Since(t).Microseconds())/1000)
	}
	slices.Sort(d)
	return d[len(d)/2], d[min(len(d)-1, (len(d)*95+99)/100-1)]
}

type status struct {
	Database struct {
		Messages int   `json:"messages"`
		DBBytes  int64 `json:"dbBytes"`
	} `json:"database"`
	Runtime struct {
		RSSBytes   int64   `json:"rssBytes"`
		CPUSeconds float64 `json:"cpuSeconds"`
	} `json:"runtime"`
	Version string `json:"version"`
}

type list struct {
	Items []struct {
		ID int64 `json:"id"`
	} `json:"items"`
	NextCursor string `json:"nextCursor"`
}

func main() {
	base := flag.String("url", "http://lightmail:8080", "LightMail URL")
	user := flag.String("user", "admin", "LightMail user")
	pass := flag.String("password", "", "LightMail password")
	accounts := flag.Int("accounts", 1, "devmail accounts to add")
	messages := flag.Int("messages", 10000, "messages per account (as given to devmail)")
	imapHost := flag.String("imap", "devmail:1993", "devmail IMAPS address")
	smtpHost := flag.String("smtp", "devmail:1465", "devmail SMTPS address")
	devPass := flag.String("devmail-password", "devmail-pass-1", "devmail account password")
	caPath := flag.String("ca", "devmail-ca.pem", "devmail CA certificate")
	reps := flag.Int("reps", 30, "repetitions per latency measure")
	flag.Parse()
	log.SetFlags(0)

	ca, err := os.ReadFile(*caPath)
	if err != nil {
		log.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	c := &client{base: strings.TrimRight(*base, "/"), http: &http.Client{Jar: jar, Timeout: 2 * time.Minute}}
	var login struct {
		CSRFToken string `json:"csrfToken"`
	}
	if _, err := c.do("POST", "/api/v1/auth/login", map[string]string{"username": *user, "password": *pass}, &login); err != nil {
		log.Fatal(err)
	}
	c.csrf = login.CSRFToken

	var st0 status
	if _, err := c.do("GET", "/api/v1/status", nil, &st0); err != nil {
		log.Fatal(err)
	}
	host, port := split(*imapHost)
	shost, sport := split(*smtpHost)
	expect := *accounts * *messages
	start := time.Now()
	for a := 1; a <= *accounts; a++ {
		email := fmt.Sprintf("dev%d@devmail.test", a)
		body := map[string]any{
			"provider": "custom", "email": email, "username": email, "password": *devPass, "displayName": email,
			"imap":     map[string]any{"host": host, "port": port, "security": "tls"},
			"smtp":     map[string]any{"host": shost, "port": sport, "security": "tls"},
			"tlsCaPem": string(ca),
		}
		if _, err := c.do("POST", "/api/v1/accounts", body, nil); err != nil {
			log.Fatal(err)
		}
	}
	added := time.Since(start)
	var first, done time.Duration
	var st status
	for {
		if _, err := c.do("GET", "/api/v1/status", nil, &st); err != nil {
			log.Fatal(err)
		}
		el := time.Since(start)
		if first == 0 && st.Database.Messages > 0 {
			first = el
		}
		if st.Database.Messages >= expect {
			done = el
			break
		}
		if el > 30*time.Minute {
			log.Fatalf("synchronisation not finished after %s: %d / %d messages", el, st.Database.Messages, expect)
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Printf("## Synchronisation (%d account(s) x %d messages, LightMail %s)\n\n", *accounts, *messages, st.Version)
	fmt.Printf("| accounts added | first messages | complete | throughput | CPU used | database |\n|---|---|---|---|---|---|\n")
	fmt.Printf("| %.2f s | %.2f s | %.1f s | %.0f msg/s | %.1f s | %.1f MB |\n\n",
		added.Seconds(), first.Seconds(), done.Seconds(), float64(expect)/done.Seconds(),
		st.Runtime.CPUSeconds-st0.Runtime.CPUSeconds, float64(st.Database.DBBytes)/1e6)

	// Let the backfill and post-sync work settle before measuring.
	time.Sleep(5 * time.Second)

	var page list
	unified := "/api/v1/messages?view=unified&limit=50"
	if _, err := c.do("GET", unified, nil, &page); err != nil {
		log.Fatal(err)
	}
	ids := []int64{}
	for len(ids) < 3**reps+10 {
		for _, it := range page.Items {
			ids = append(ids, it.ID)
		}
		if page.NextCursor == "" {
			break
		}
		if _, err := c.do("GET", unified+"&cursor="+url.QueryEscape(page.NextCursor), nil, &page); err != nil {
			log.Fatal(err)
		}
	}
	if len(ids) < 2**reps {
		log.Fatalf("not enough messages to measure: %d", len(ids))
	}
	get := func(p string) func(int) error {
		return func(int) error { _, err := c.do("GET", p, nil, nil); return err }
	}
	search := func(q string) func(int) error { return get("/api/v1/search?q=" + url.QueryEscape(q)) }
	type row struct {
		name string
		fn   func(int) error
	}
	cursor := ""
	rows := []row{
		{"Unified inbox, first page (50)", get(unified)},
		{"Next pages (scroll)", func(i int) error {
			if i == 0 {
				cursor = ""
			}
			p := unified
			if cursor != "" {
				p += "&cursor=" + url.QueryEscape(cursor)
			}
			var l list
			_, err := c.do("GET", p, nil, &l)
			cursor = l.NextCursor
			return err
		}},
		{"Starred", get("/api/v1/messages?view=starred&limit=50")},
		{"Unread filter", get(unified + "&unread=1")},
		{"Full text “facture”", search("facture")},
		{"from:alice", search("from:alice")},
		{"has:attachment is:unread", search("has:attachment is:unread")},
		{"subject:contrat after:2025-01-01", search("subject:contrat after:2025-01-01")},
		{"Folders + counters", func(int) error {
			if _, err := c.do("GET", "/api/v1/folders", nil, nil); err != nil {
				return err
			}
			_, err := c.do("GET", "/api/v1/counters", nil, nil)
			return err
		}},
		{"Open a message (body fetched over IMAP)", func(i int) error {
			_, err := c.do("GET", fmt.Sprintf("/api/v1/messages/%d", ids[i]), nil, nil)
			return err
		}},
		{"Open a message (body cached)", func(i int) error {
			_, err := c.do("GET", fmt.Sprintf("/api/v1/messages/%d", ids[i]), nil, nil)
			return err
		}},
		{"Sanitised HTML document", func(i int) error {
			_, err := c.do("GET", fmt.Sprintf("/api/v1/messages/%d/body.html", ids[i]), nil, nil)
			return err
		}},
	}
	fmt.Printf("## API latency (ms, p50 / p95, %d repetitions)\n\n| request | p50 / p95 |\n|---|---|\n", *reps)
	for _, r := range rows {
		p50, p95 := timed(*reps, r.fn)
		fmt.Printf("| %s | %.1f / %.1f |\n", r.name, p50, p95)
	}

	time.Sleep(10 * time.Second)
	if _, err := c.do("GET", "/api/v1/status", nil, &st); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("\nRSS after measures (idle): %.1f MB\n", float64(st.Runtime.RSSBytes)/1e6)
}

func split(hp string) (string, int) {
	i := strings.LastIndexByte(hp, ':')
	var p int
	fmt.Sscan(hp[i+1:], &p)
	return hp[:i], p
}
