package browserfriend

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/zalando/go-keyring"
)

// Saved sign-ins live in the system's keychain (the macOS Keychain, the Windows Credential Manager,
// the Secret Service on Linux), one item per site, which the person adds with
// browserfriend password add. The agent never reads one: type({saved}) types it on its site, and the
// password is cut from everything the session returns after.

// keyringService names browserfriend's items in the keychain.
const keyringService = "browserfriend"

// SignIn is a saved username and password.
type SignIn struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// SaveSignIn keeps signIn for site (bank.com covers its subdomains too) in the system's keychain.
func SaveSignIn(site string, signIn SignIn) error {
	if !siteName.MatchString(site) {
		return fmt.Errorf("%q is not a site: give its name, such as bank.com, without https:// or a path", site)
	}

	if signIn.Password == "" {
		return errors.New("the password is empty")
	}

	data, _ := json.Marshal(signIn)

	return keyring.Set(keyringService, site, string(data))
}

// ForgetSignIn removes the sign-in saved for site.
func ForgetSignIn(site string) error {
	err := keyring.Delete(keyringService, site)
	if errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("no sign-in is saved for %s", site)
	}

	return err
}

// SavedSites are the sites with a saved sign-in, sorted.
func SavedSites() ([]string, error) {
	sites, err := keyring.ListUsers(keyringService)
	if err != nil {
		return nil, err
	}

	slices.Sort(sites)

	return sites, nil
}

// savedSignIn is the sign-in saved for host or the nearest site it is a subdomain of, and that site;
// "" when none is saved.
func savedSignIn(host string) (string, SignIn, error) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")

	for site := host; site != ""; {
		data, err := keyring.Get(keyringService, site)
		if err == nil {
			var signIn SignIn
			if err := json.Unmarshal([]byte(data), &signIn); err != nil {
				return "", SignIn{}, fmt.Errorf("the sign-in saved for %s is unreadable: save it again", site)
			}

			return site, signIn, nil
		}

		if !errors.Is(err, keyring.ErrNotFound) {
			return "", SignIn{}, fmt.Errorf("reading the keychain: %w", err)
		}

		_, site, _ = strings.Cut(site, ".")
	}

	return "", SignIn{}, nil
}

// cutSecrets is what a function returned, with every saved password typed this session cut out of it.
// A program could still read a password in other forms (reversed, say): this keeps one from reaching
// the agent by mistake, as a query that reads a form's fields would.
func (s *Session) cutSecrets(value any) any {
	s.mutex.Lock()
	secrets := s.secrets
	s.mutex.Unlock()

	return cutSecrets(value, secrets)
}

func (s *Session) cutSecretsError(err error) error {
	if err == nil {
		return nil
	}

	s.mutex.Lock()
	secrets := s.secrets
	s.mutex.Unlock()

	if cut, ok := cutSecrets(err.Error(), secrets).(string); ok && cut != err.Error() {
		return errors.New(cut)
	}

	return err
}

// cutSecrets is value with each of secrets replaced by [saved password]: a string as it is, anything
// else as its JSON, whose strings hold a secret escaped.
func cutSecrets(value any, secrets []string) any {
	if len(secrets) == 0 || value == nil {
		return value
	}

	if text, ok := value.(string); ok {
		for _, secret := range secrets {
			text = strings.ReplaceAll(text, secret, "[saved password]")
		}

		return text
	}

	data, err := json.Marshal(value)
	if err != nil {
		return value
	}

	cut := string(data)

	for _, secret := range secrets {
		escaped, _ := json.Marshal(secret)
		cut = strings.ReplaceAll(cut, string(escaped[1:len(escaped)-1]), "[saved password]")
	}

	if cut == string(data) {
		return value
	}

	return json.RawMessage(cut)
}
