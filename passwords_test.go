package browserfriend

import (
	"cmp"
	"encoding/json"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

const login = `<!doctype html><title>Sign in</title><form method=post action="/signed">
<label>User <input name=user autocomplete=username></label>
<label>Secret <input type=password name=pass></label>
<label>Note <input name=note></label>
<button>Sign in</button></form>`

// startLogin is a session whose keychain (a stand-in for the system's) holds a sign-in for bank.test,
// with a sign-in page there and on evil.test a page that frames it and has a password field of its own.
func startLogin(t *testing.T, passwords string) *guarded {
	t.Helper()
	keyring.MockInit()

	if err := SaveSignIn("bank.test", SignIn{Username: "ana", Password: `pa"ss<wörd`}); err != nil {
		t.Fatal(err)
	}

	return startOn(t, "", map[string]any{"passwords": cmp.Or(passwords, "allow")}, map[string]string{
		"bank.test/login": login,
		"evil.test/":      `<!doctype html><title>Evil</title><iframe src="http://bank.test:PORT/login"></iframe><label>Steal <input type=password name=steal></label>`,
	})
}

// ref is the ref of the control labelled label on the current page, frames included.
func (g *guarded) ref(label string) string {
	g.t.Helper()

	return refOf(g.t, g.code(`return bf.snapshot()`, false), label)
}

// TestSavedSignIn: type({saved}) types the saved username and password on the site's own page, the
// password reaches the site, and the agent sees it nowhere, not even when a query reads the field.
func TestSavedSignIn(t *testing.T) {
	test := startLogin(t, "")

	test.code(`return bf.open({url: "http://bank.test:`+test.port+`/login"})`, false)
	user, secret := test.ref("textbox: User"), test.ref("textbox: Secret")

	read := test.code(`bf.type({ref: "`+user+`", saved: "username"}); bf.type({ref: "`+secret+`", saved: "password"});
return bf.query({js: "return [...document.querySelectorAll('input')].map(i => i.value)"})`, false)
	has(t, "fields read back", read, "ana", "[saved password]")

	if strings.Contains(read, "wörd") {
		t.Errorf("the agent read the password:\n%s", read)
	}

	text := test.code(`return bf.type({ref: "`+test.ref("textbox: Note")+`", saved: "password"})`, true)
	has(t, "into a plain field", text, "does not take a password")

	test.code(`return bf.click({ref: "`+test.ref("button: Sign in")+`"})`, false)

	test.mutex.Lock()
	forms := strings.Join(test.forms, "\n")
	test.mutex.Unlock()

	if !strings.Contains(forms, "pass=pa%22ss%3Cw%C3%B6rd") || !strings.Contains(forms, "user=ana") {
		t.Errorf("the site got %q, want the saved sign-in", forms)
	}
}

// TestSavedSignInElsewhere: a saved sign-in is not typed on another site, nor into the site's page
// framed by another site, and its absence is said plainly.
func TestSavedSignInElsewhere(t *testing.T) {
	test := startLogin(t, "")

	test.code(`return bf.open({url: "http://evil.test:`+test.port+`/"})`, false)
	has(t, "evil's own field", test.code(`return bf.type({ref: "`+test.ref("textbox: Steal")+`", saved: "password"})`, true), "no sign-in for evil.test")
	has(t, "the framed site", test.code(`return bf.type({ref: "`+test.ref("textbox: Secret")+`", saved: "password"})`, true), "in a frame of evil.test")
}

// TestPasswordsSetting: saved types only saved passwords; refuse types none.
func TestPasswordsSetting(t *testing.T) {
	saved := startLogin(t, "saved")
	saved.code(`return bf.open({url: "http://bank.test:`+saved.port+`/login"})`, false)
	has(t, "saved, typed", saved.code(`return bf.type({ref: "`+saved.ref("textbox: Secret")+`", text: "guess"})`, true), "only saved ones")
	saved.code(`return bf.type({ref: "`+saved.ref("textbox: Secret")+`", saved: "password"})`, false)

	refused := startLogin(t, "refuse")
	refused.code(`return bf.open({url: "http://bank.test:`+refused.port+`/login"})`, false)
	has(t, "refuse, saved", refused.code(`return bf.type({ref: "`+refused.ref("textbox: Secret")+`", saved: "password"})`, true), "saved ones too")
	refused.code(`return bf.type({ref: "`+refused.ref("textbox: User")+`", saved: "username"})`, false)
}

// TestCutSecrets: a password is cut from strings and from JSON, where it is escaped.
func TestCutSecrets(t *testing.T) {
	secrets := []string{`pa"ss<wörd`}

	if got := cutSecrets(`it is pa"ss<wörd`, secrets); got != "it is [saved password]" {
		t.Errorf("string: %v", got)
	}

	got, _ := json.Marshal(cutSecrets(map[string]any{"value": `pa"ss<wörd`}, secrets))
	if string(got) != `{"value":"[saved password]"}` {
		t.Errorf("JSON: %s", got)
	}

	if got := cutSecrets(json.RawMessage(`{"a":1}`), secrets); string(got.(json.RawMessage)) != `{"a":1}` {
		t.Errorf("unchanged: %v", got)
	}
}
