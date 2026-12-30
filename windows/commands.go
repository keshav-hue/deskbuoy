package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"
)

var typed = bufio.NewReader(os.Stdin)

func ask(prompt string, secret bool) (string, error) {
	fmt.Print(prompt)
	if secret && term.IsTerminal(int(os.Stdin.Fd())) {
		answer, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		return string(answer), err
	}
	line, err := typed.ReadString('\n')
	return strings.TrimRight(line, "\r\n"), err
}

func askNew() (string, error) {
	password, err := ask("Password: ", true)
	if err != nil {
		return "", err
	}
	if err := checkPassword(password); err != nil {
		return "", err
	}
	again, err := ask("Same password again: ", true)
	if err == nil && again != password {
		err = errors.New("The passwords did not match. Nothing was changed.")
	}
	return password, err
}

// runCommand is for typed commands: setup, codes, password, logout-all.
func runCommand(name string) error {
	show := func(codes []string, err error) error {
		if err != nil {
			return err
		}
		fmt.Println("\nWrite these down. They are shown only once, and each works for a single login.")
		for i, code := range codes {
			fmt.Printf("%2d.  %s\n", i+1, displayCode(code))
		}
		return nil
	}
	switch name {
	case "setup":
		if hasLogin() {
			fmt.Println("A login already exists. Continuing replaces the password and all codes.")
			if answer, err := ask("Type yes to continue: ", false); err != nil || answer != "yes" {
				return errors.New("Nothing was changed.")
			}
		}
		password, err := askNew()
		if err != nil {
			return err
		}
		return show(createLogin(password))
	case "codes":
		return show(replaceCodes())
	case "password":
		password, err := askNew()
		if err != nil {
			return err
		}
		return changePassword(password)
	case "logout-all":
		return logoutEveryone()
	}
	return errors.New("Unknown command. Use: setup, codes, password or logout-all.")
}
