package cli

import (
	"context"
	"fmt"

	"github.com/mxcd/mailotron/internal/imapclient"
	"github.com/mxcd/mailotron/internal/web"
	"github.com/mxcd/mailotron/ui"
	cli "github.com/urfave/cli/v3"
)

func serveCommand() *cli.Command {
	return &cli.Command{
		Name:  "serve",
		Usage: "serve the web UI (latest messages + AI reply drafting)",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "addr", Value: "127.0.0.1:8471", Usage: "listen address"},
		},
		Action: serveAction,
	}
}

func serveAction(_ context.Context, cmd *cli.Command) error {
	cfg, err := loadConfig(cmd)
	if err != nil {
		return err
	}
	acc, err := resolveAccount(cmd, cfg)
	if err != nil {
		return err
	}
	if acc.IMAP == nil {
		return fmt.Errorf("account %q has no imap configuration", acc.Name)
	}
	factory := func() (web.Mailbox, error) {
		c, err := imapclient.Connect(acc.IMAP)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
	srv := web.New(cfg, acc, ui.FS(), factory)
	fmt.Fprintf(cmd.Root().Writer, "mailotron web UI on http://%s\n", cmd.String("addr"))
	return srv.ListenAndServe(cmd.String("addr"))
}

