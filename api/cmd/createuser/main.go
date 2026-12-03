// Command createuser creates an internal user directly in the database. It
// creates the first manager and the E2E test accounts; users are normally
// managed by the manager in the app (#9). The creation is recorded in the
// audit log without an author.
//
//	DATABASE_URL=... go run ./cmd/createuser -email maria@quinta.pt -name Maria -role gestor
//
// The password never goes on the command line (it would stay in the shell
// history): it is asked in the terminal without echo, or read from
// NEW_USER_PASSWORD or from the first line of stdin.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/VascoDuart/loja-da-quinta/api/internal/audit"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/db"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/password"
	"github.com/VascoDuart/loja-da-quinta/api/internal/users"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	email := flag.String("email", "", "the user's e-mail (required)")
	name := flag.String("name", "", "name to show (required)")
	role := flag.String("role", "", "gestor or funcionario (required)")
	ifMissing := flag.Bool("if-missing", false, "do not fail if the e-mail already exists (for scripts)")
	flag.Parse()

	if *email == "" || *name == "" || *role == "" {
		flag.Usage()
		return errors.New("-email, -name and -role are required")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	pw, err := readPassword()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	pool, err := db.NewPool(ctx, url, 1)
	if err != nil {
		return err
	}
	defer pool.Close()

	// No SessionRevoker: this command only creates users.
	repo := users.NewPostgresRepo(pool, audit.NewPostgresStore(pool))
	svc, err := users.NewService(ctx, repo, password.New(password.OWASP, 1), nil)
	if err != nil {
		return err
	}
	u, err := svc.Create(ctx, users.NewUser{Email: *email, Name: *name, Role: identity.Role(*role), Password: pw})
	if errors.Is(err, users.ErrEmailTaken) && *ifMissing {
		fmt.Println("The user already exists; nothing to do.")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Printf("User created: %s (%s)\n", u.Email, u.Role)
	return nil
}

func readPassword() (string, error) {
	if pw, ok := os.LookupEnv("NEW_USER_PASSWORD"); ok {
		return pw, nil
	}
	fd := int(os.Stdin.Fd()) //nolint:gosec // G115: a file descriptor fits in an int
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("could not read the password from stdin")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}

	fmt.Fprint(os.Stderr, "Password (12 to 128 characters): ")
	first, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	fmt.Fprint(os.Stderr, "Repeat the password: ")
	second, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if string(first) != string(second) {
		return "", errors.New("the passwords do not match")
	}
	return string(first), nil
}
