package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// task is one site to open. A challenge with a check is scored by it: JavaScript run in the page at
// each observation, returning {pass, detail}. Every other task is scored by the judge.
type task struct {
	ID    string `json:"task_id"`
	URL   string `json:"website"`
	Tests string `json:"-"` // what a challenge tests, for the table
	Check string `json:"-"`
}

// challenges are public pages that each show one kind of bot check, plus real sites whose bot
// protection is recorded as it is seen (the vendor signals in each result), not assumed.
var challenges = []task{
	{
		ID: "cloudflare-challenge", URL: "https://www.scrapingcourse.com/cloudflare-challenge", Tests: "Cloudflare managed challenge",
		Check: `const t = document.body ? document.body.innerText : ''; return {pass: /You bypassed the Cloudflare challenge/.test(t), detail: document.title}`,
	},
	{
		ID: "cloudflare-antibot", URL: "https://www.scrapingcourse.com/antibot-challenge", Tests: "Cloudflare antibot challenge",
		Check: `const t = document.body ? document.body.innerText : ''; return {pass: /You bypassed the Antibot challenge/.test(t), detail: document.title}`,
	},
	{
		ID: "nowsecure", URL: "https://nowsecure.nl/", Tests: "Cloudflare challenge (nodriver's test page)",
		Check: `const t = document.body ? document.body.innerText : ''; return {pass: !/just a moment/i.test(document.title) && /nowsecure/i.test(t), detail: document.title}`,
	},
	{ID: "turnstile-non-interactive", URL: "https://peet.ws/turnstile-test/non-interactive.html", Tests: "Turnstile, no click", Check: turnstileCheck},
	{ID: "turnstile-invisible", URL: "https://peet.ws/turnstile-test/invisible.html", Tests: "Turnstile, invisible", Check: turnstileCheck},
	{ID: "turnstile-managed", URL: "https://peet.ws/turnstile-test/managed.html", Tests: "Turnstile, managed (may ask for a click)", Check: turnstileCheck},
	{
		ID: "recaptcha-v3", URL: "https://recaptcha-demo.appspot.com/recaptcha-v3-request-scores.php", Tests: "reCAPTCHA v3 score (0.7 or more passes)",
		Check: `const m = (document.body ? document.body.innerText : '').match(/"score":\s*([0-9.]+)/); return m ? {pass: parseFloat(m[1]) >= 0.7, detail: 'score ' + m[1]} : {pass: false, detail: 'no score shown'}`,
	},
	// Real sites, judged like Stealth Bench: can their ordinary content be reached?
	{ID: "leboncoin", URL: "https://www.leboncoin.fr/", Tests: "real site"},
	{ID: "zillow", URL: "https://www.zillow.com/", Tests: "real site"},
	{ID: "footlocker", URL: "https://www.footlocker.com/", Tests: "real site"},
	{ID: "nike", URL: "https://www.nike.com/", Tests: "real site"},
	{ID: "ticketmaster", URL: "https://www.ticketmaster.com/", Tests: "real site"},
	{ID: "hyatt", URL: "https://www.hyatt.com/", Tests: "real site"},
}

const turnstileCheck = `const f = document.querySelector('[name=cf-turnstile-response]'); const n = f && f.value ? f.value.length : 0; return {pass: n > 0, detail: n > 0 ? 'token issued' : 'no token'}`

// The Stealth Bench V2 dataset at a pinned commit, and the checksum its protocol.json gives for the
// decrypted tasks.
const (
	benchCommit  = "4b9ceaaffe3b398a57fe91fb17a09d1964ef0fcb"
	benchDataset = "https://raw.githubusercontent.com/browser-use/browser-infra-stealth-bench/" + benchCommit + "/Stealth_Bench_V2.enc"
	benchSHA256  = "6dee4f2eb9954c96445222b0fb8b7228689300f84001de4ba4ee9a952b0f3228"
)

// stealthBench downloads the dataset once into cache (under detect/out), decrypts it and checks it.
func stealthBench(cache string) ([]task, error) {
	file := filepath.Join(cache, "Stealth_Bench_V2."+benchCommit[:12]+".enc")

	if _, err := os.Stat(file); err != nil {
		client := &http.Client{Timeout: time.Minute}

		response, err := client.Get(benchDataset)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()

		if response.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("dataset: %s", response.Status)
		}

		data, err := io.ReadAll(response.Body)
		if err != nil {
			return nil, err
		}

		os.MkdirAll(cache, 0o700)

		if err := os.WriteFile(file, data, 0o600); err != nil {
			return nil, err
		}
	}

	encoded, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}

	token, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil {
		return nil, err
	}

	raw, err := decryptFernet(fernetKey(), string(token))
	if err != nil {
		return nil, err
	}

	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != benchSHA256 {
		return nil, fmt.Errorf("dataset checksum %x, want %s", sum, benchSHA256)
	}

	var tasks []task
	if err := json.Unmarshal(raw, &tasks); err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	for _, t := range tasks {
		seen[t.ID] = true
	}

	if len(tasks) != 100 || len(seen) != 100 {
		return nil, fmt.Errorf("dataset has %d tasks, %d distinct: want 100", len(tasks), len(seen))
	}

	return tasks, nil
}
