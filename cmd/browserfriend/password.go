package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/singh-pk/browserfriend"
)

// password adds, lists or removes the sign-ins saved in the system's keychain, which an agent types with
// type({saved}) without seeing them. add asks for the username and password: the password is not shown
// as it is typed, and either may come on stdin instead, a line each, from a password manager's command.
func password(rest []string, stdin io.Reader, stdout io.Writer) error {
	action, site := "", ""
	if len(rest) > 0 {
		action = rest[0]
	}

	if len(rest) > 1 {
		site = strings.ToLower(rest[1])
	}

	switch {
	case action == "list" && len(rest) == 1:
		sites, err := browserfriend.SavedSites()
		if err != nil {
			return err
		}

		if len(sites) == 0 {
			fmt.Fprintln(stdout, "No sign-ins are saved. Save one with: browserfriend password add <site>")
		}

		for _, site := range sites {
			fmt.Fprintln(stdout, site)
		}

		return nil
	case action == "remove" && len(rest) == 2:
		if err := browserfriend.ForgetSignIn(site); err != nil {
			return err
		}

		fmt.Fprintln(stdout, "Removed the sign-in for", site)

		return nil
	case action == "add" && len(rest) == 2:
		return addPassword(site, stdin, stdout)
	}

	return errors.New("password takes: add <site>, list, or remove <site>")
}

func addPassword(site string, stdin io.Reader, stdout io.Writer) error {
	lines := bufio.NewReader(stdin)
	file, isFile := stdin.(*os.File)
	terminal := isFile && term.IsTerminal(int(file.Fd()))

	if terminal {
		fmt.Fprintf(stdout, "Username for %s (Enter for none): ", site)
	}

	username, err := readLine(lines)
	if err != nil {
		return err
	}

	var secret string

	if terminal {
		fmt.Fprint(stdout, "Password (not shown): ")

		typed, err := term.ReadPassword(int(file.Fd()))

		fmt.Fprintln(stdout) // the Enter typed was not shown

		if err != nil {
			return err
		}

		secret = string(typed)
	} else if secret, err = readLine(lines); err != nil {
		return err
	}

	if err := browserfriend.SaveSignIn(site, browserfriend.SignIn{Username: username, Password: secret}); err != nil {
		return err
	}

	fmt.Fprintf(stdout, "Saved in the system keychain. Your agent can now sign in to %s without seeing the password.\n", site)

	return nil
}

// readLine is the next line of lines without its line ending; the last line may lack one.
func readLine(lines *bufio.Reader) (string, error) {
	line, err := lines.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", err
	}

	return strings.TrimRight(line, "\r\n"), nil
}
