package printagent

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aiju/emilinventory/internal/label"
	"github.com/aiju/emilinventory/internal/ql"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// Main is the command line of the stand-alone helper (cmd/inventory-printer).
func Main(version string, args []string) error {
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "", "run":
		return RunCmd(version, args)
	case "test":
		return TestCmd(args)
	case "status":
		return StatusCmd(args)
	case "version":
		fmt.Println(version)
		return nil
	default:
		fmt.Fprintf(os.Stderr, `usage: inventory-printer [command] [flags]

commands:
  run      fetch print jobs from the inventory and print them (default)
  test     print a test label directly, logging every step
  status   show the printer's status, including the raw status block
  version  print the version

Run a command with -h for its flags.
`)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// RunCmd runs the helper: it fetches print jobs from the server and sends
// them to the label printer on the local network.
func RunCmd(version string, args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	server := fs.String("server", env("EMILINV_AGENT_SERVER", ""), "URL of the inventory, e.g. https://inv.aiju.de (EMILINV_AGENT_SERVER)")
	token := fs.String("token", env("EMILINV_AGENT_TOKEN", ""), "printer token from Settings → Printer (EMILINV_AGENT_TOKEN)")
	printer := fs.String("printer", env("EMILINV_PRINTER", ""), "printer address, e.g. 192.168.1.50 (EMILINV_PRINTER)")
	fs.Parse(args)
	if *server == "" || *token == "" || *printer == "" {
		fs.Usage()
		return fmt.Errorf("-server, -token and -printer are required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	a := &Agent{Server: *server, Token: *token, Printer: *printer, Version: version}
	if err := a.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// StatusCmd shows the printer's status over SNMP, with the raw status block.
func StatusCmd(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	printer := fs.String("printer", env("EMILINV_PRINTER", ""), "printer address (EMILINV_PRINTER)")
	fs.Parse(args)
	if *printer == "" {
		fs.Usage()
		return fmt.Errorf("-printer is required")
	}
	st, err := ql.SNMPStatus(context.Background(), *printer)
	if err != nil {
		return err
	}
	fmt.Println(st)
	for i := 0; i < len(st.Raw); i += 8 {
		fmt.Printf("%2d: % x\n", i, st.Raw[i:min(i+8, len(st.Raw))])
	}
	return nil
}

// TestCmd prints a test label directly, logging every step.
func TestCmd(args []string) error {
	fs := flag.NewFlagSet("test", flag.ExitOnError)
	printer := fs.String("printer", env("EMILINV_PRINTER", ""), "printer address, e.g. 192.168.1.50 (EMILINV_PRINTER)")
	sizeKey := fs.String("size", "", "label roll if the printer doesn't say (29x90, 62x29, 62, 29, 12)")
	plain := fs.Bool("plain", false, "send like brother_ql: no waiting for status replies")
	fs.Parse(args)
	if *printer == "" {
		fs.Usage()
		return fmt.Errorf("-printer is required")
	}
	ctx := context.Background()

	log.Printf("asking %s for its status over SNMP…", *printer)
	st, err := ql.SNMPStatus(ctx, *printer)
	viaSNMP := err == nil
	if err != nil {
		log.Printf("no SNMP status (%v); asking on the print port…", err)
		if st, err = ql.QueryStatus(ctx, *printer); err != nil {
			return fmt.Errorf("can't reach the printer: %w", err)
		}
	}
	var sz label.Size
	if st == nil {
		log.Printf("the printer accepted the connection but didn't answer the status request")
	} else {
		log.Printf("printer: %s", st)
		if s, ok := label.SizeForMedia(st.MediaType, st.MediaWidth, st.MediaLength, st.TwoColor()); ok {
			sz = s
		}
	}
	if *sizeKey != "" {
		s, ok := label.SizeByKey(*sizeKey)
		if !ok {
			return fmt.Errorf("unknown size %q", *sizeKey)
		}
		sz = s
	}
	if sz.Key == "" {
		sz, _ = label.SizeByKey(label.DefaultSize)
		log.Printf("roll unknown, assuming %s (use -size to choose)", sz.Name)
	} else {
		log.Printf("printing on %s", sz.Name)
	}

	planes, err := label.RenderPlanes(sz, "HTTPS://EXAMPLE.ORG/TEST", 12345, "Test label "+time.Now().Format("15:04:05"))
	if err != nil {
		return err
	}
	label.ThresholdPlanes(planes)
	job, err := ql.Job([]ql.Page{planes}, sz.Media, sz.Across)
	if err != nil {
		return err
	}
	if viaSNMP && len(st.Errors) > 0 {
		return fmt.Errorf("the printer reports a problem, not printing: %s", strings.Join(st.Errors, ", "))
	}
	// With SNMP the outcome is checked there; the print port stays silent.
	res, err := ql.Print(ctx, *printer, job, 1, ql.Options{Plain: *plain || viaSNMP, Logf: log.Printf})
	if err != nil {
		return err
	}
	if viaSNMP {
		time.Sleep(3 * time.Second)
		after, err := ql.SNMPStatus(ctx, *printer)
		switch {
		case err != nil:
			log.Printf("sent; couldn't read the status afterwards: %v", err)
		case len(after.Errors) > 0:
			return fmt.Errorf("the printer reports: %s", strings.Join(after.Errors, ", "))
		default:
			log.Printf("sent; the printer reports no problems (%s)", after)
		}
		return nil
	}
	switch {
	case *plain:
		log.Printf("sent (plain mode: not waiting for the printer)")
	case res != nil && res.StatusType == ql.StatusCompleted:
		log.Printf("the printer reports: printing completed")
	default:
		log.Printf("sent, but the printer didn't confirm printing")
	}
	return nil
}
