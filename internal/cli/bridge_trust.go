package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/bridgetls"
)

// runBridgeTrust is available before the wizard or profile migration. It
// never opens a mailbox or learns trust from a network connection.
func runBridgeTrust(args []string, stdout, stderr io.Writer) int {
	const usage = "Usage: herald bridge-trust -cert <public.pem> [-replace] | herald bridge-trust -check"
	fs := flag.NewFlagSet("herald bridge-trust", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("cert", "", "Bridge public certificate")
	replace := fs.Bool("replace", false, "Replace the imported certificate")
	check := fs.Bool("check", false, "Report the default trust setting")
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stdout, usage)
		fmt.Fprintln(stdout, "Supply only the public certificate exported by your local Proton Mail Bridge. Keep its private key separate.")
		fmt.Fprintln(stdout, "-check shows the user default offline. It does not inspect profile overrides or test connectivity.")
		return 0
	}
	if err != nil || fs.NArg() != 0 || (*check && (*path != "" || *replace)) || (!*check && (strings.TrimSpace(*path) == "" || strings.HasPrefix(*path, "-"))) {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	var status string
	if *check {
		status, err = bridgetls.Status()
	} else {
		status, err = bridgetls.Import(*path, *replace)
	}
	if err != nil {
		fmt.Fprintln(stderr, "Bridge trust:", err)
		return 1
	}
	fmt.Fprintln(stdout, "Local Proton Mail Bridge:", status)
	return 0
}
