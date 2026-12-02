// Package adm implements the small subset of the admin CLI needed before the
// S3 listener exists: account creation and access-key management.
package adm

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/auth/credentials"
	"github.com/VibolSovichea/distributed-drive/internal/id"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

// Usage is printed by the CLI when the command line is incomplete.
const Usage = `Usage:
  dd adm create-account <name>
  dd adm create-key <account-id>
  dd adm revoke-key <access-key>
`

// ErrUsage marks a command-line error.
var ErrUsage = errors.New("adm: invalid command line")

// Options is everything the commands need.
type Options struct {
	Store       metadata.Store
	Credentials *credentials.Manager
	Out         io.Writer
	Now         func() time.Time
}

// Run dispatches an "adm" subcommand.
func Run(ctx context.Context, opts Options, args []string) error {
	if opts.Out == nil {
		opts.Out = io.Discard
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Store == nil {
		return errors.New("adm: a metadata store is required")
	}

	if len(args) == 0 {
		return ErrUsage
	}

	switch args[0] {
	case "create-account":
		return createAccount(ctx, opts, args[1:])
	case "create-key":
		return createKey(ctx, opts, args[1:])
	case "revoke-key":
		return revokeKey(ctx, opts, args[1:])
	case "help", "-h", "--help":
		_, err := io.WriteString(opts.Out, Usage)
		return err
	default:
		return fmt.Errorf("%w: unknown command %q", ErrUsage, args[0])
	}
}

func createAccount(ctx context.Context, opts Options, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: create-account takes one name", ErrUsage)
	}

	name := strings.TrimSpace(args[0])
	now := opts.Now().UTC()
	account := metadata.Account{
		ID:        id.New(),
		Name:      name,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := opts.Store.CreateAccount(ctx, account); err != nil {
		return err
	}

	_, err := fmt.Fprintf(opts.Out, "account_id=%s\n", account.ID)
	return err
}

func createKey(ctx context.Context, opts Options, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: create-key takes one account id", ErrUsage)
	}
	if opts.Credentials == nil {
		return errors.New("adm: create-key needs the credential manager")
	}

	credential, secret, err := opts.Credentials.Create(ctx, strings.TrimSpace(args[0]))
	if err != nil {
		return err
	}

	return writeLines(opts.Out,
		"access_key="+credential.AccessKey,
		"secret_key="+secret,
	)
}

func revokeKey(ctx context.Context, opts Options, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: revoke-key takes one access key", ErrUsage)
	}
	if opts.Credentials == nil {
		return errors.New("adm: revoke-key needs the credential manager")
	}

	accessKey := strings.TrimSpace(args[0])
	if err := opts.Credentials.Revoke(ctx, accessKey); err != nil {
		return err
	}

	_, err := fmt.Fprintf(opts.Out, "revoked=%s\n", accessKey)
	return err
}

func writeLines(w io.Writer, lines ...string) error {
	buffered := bufio.NewWriter(w)
	for _, line := range lines {
		if _, err := buffered.WriteString(line + "\n"); err != nil {
			return err
		}
	}
	return buffered.Flush()
}
