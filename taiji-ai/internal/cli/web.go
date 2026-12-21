package cli

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/mdp/qrterminal/v3"
	"github.com/spf13/cobra"

	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/server/web"
)

func newWebCmd(app *App) *cobra.Command {
	var addr, token, apkPath string
	var allowRemote, lan bool

	cmd := &cobra.Command{
		Use:   "web",
		Short: "Start the Taiji Web UI server (REST + WebSocket)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if token == "" {
				token = os.Getenv("TAIJI_WEB_TOKEN")
			}
			if lan && addr == "127.0.0.1:7331" {
				addr = "0.0.0.0:7331"
			}
			opts := web.Options{
				Addr:        addr,
				Token:       token,
				AllowRemote: allowRemote,
				LAN:         lan,
				APKPath:     apkPath,
				StatePath:   web.DefaultLANStatePath(),
				UsersPath:   web.DefaultUsersPath(),
			}
			if lan {
				opts.PairingCode = web.NewPairingCode()
			}
			if err := web.ValidateListenAddr(opts.Addr, opts); err != nil {
				return err
			}
			rt, err := runtime.New(cmd.Context(), app.Config, app.runtimeOptions(cmd))
			if err != nil {
				return err
			}
			defer rt.Close()
			if rt.Questions != nil {
				rt.Questions.SetPrompter(nil)
			}
			srv := web.NewServer(rt, opts)
			defer srv.Shutdown()

			if lan {
				if adv := startLANMDNS(addr, srv); adv != nil {
					defer adv.Close()
				}
				loginURL, adminPairURL := web.BuildLANURLs(addr, opts.PairingCode)
				runtimePath := web.DefaultLANRuntimePath()
				_ = web.WriteLANRuntime(runtimePath, web.LANRuntimeInfo{
					PID:          os.Getpid(),
					Addr:         addr,
					LoginURL:     loginURL,
					AdminPairURL: adminPairURL,
					PairingCode:  opts.PairingCode,
				})
				defer web.ClearLANRuntime(runtimePath)
			}

			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			errCh := make(chan error, 1)
			go func() {
				errCh <- srv.ListenAndServe()
			}()

			fmt.Fprintf(cmd.ErrOrStderr(), "taiji web listening on http://%s\n", addr)
			if lan {
				printLANPairing(cmd, addr, opts.PairingCode, srv.ResolveAPKPath() != "")
			}
			select {
			case <-ctx.Done():
				return nil
			case err := <-errCh:
				return err
			}
		},
	}
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:7331", "listen address")
	cmd.Flags().StringVar(&token, "token", "", "bearer token (or TAIJI_WEB_TOKEN)")
	cmd.Flags().BoolVar(&allowRemote, "allow-remote", false, "allow non-loopback bind when token is set")
	cmd.Flags().BoolVar(&lan, "lan", false, "serve on the local network (0.0.0.0) with a pairing QR code")
	cmd.Flags().StringVar(&apkPath, "apk", "", "path to pre-built Taiji Android APK (or TAIJI_ANDROID_APK)")
	return cmd
}

func startLANMDNS(addr string, srv *web.Server) *web.MDNSAdvertiser {
	hostIP := web.FirstPrivateIPv4()
	if hostIP == "" {
		return nil
	}
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil || portStr == "" {
		portStr = "7331"
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		port = 7331
	}
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "taiji"
	}
	adv, err := web.StartMDNS(web.MDNSConfig{
		InstanceName: "Taiji-" + hostname,
		HostName:     hostname,
		Port:         port,
		IP:           net.ParseIP(hostIP),
		ServerID:     srv.ServerID(),
		ServerName:   hostname,
	})
	if err != nil {
		return nil
	}
	return adv
}

func lanLoginURL(host, port string) string {
	return fmt.Sprintf("http://%s:%s/", host, port)
}

func printLANPairing(cmd *cobra.Command, addr, code string, apkAvailable bool) {
	host := web.FirstPrivateIPv4()
	if host == "" {
		host = "127.0.0.1"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		port = "7331"
	}
	writeLANPairing(cmd.ErrOrStderr(), host, port, code, apkAvailable)
}

func writeLANPairing(out io.Writer, host, port, code string, apkAvailable bool) {
	link := lanLoginURL(host, port)
	fmt.Fprintln(out, "LAN mode: only private-network clients can connect.")
	fmt.Fprintln(out, "Scan this QR to open Taiji and sign in (same Wi-Fi):")
	fmt.Fprintln(out)
	qrterminal.GenerateHalfBlock(link, qrterminal.L, out)
	fmt.Fprintln(out)
	fmt.Fprintln(out, link)
	if code != "" {
		fmt.Fprintln(out, "Admin pairing code (manual entry):", code)
	}
	if apkAvailable {
		fmt.Fprintln(out, "Android app install: ready (Install button will appear on Android browsers).")
	} else {
		fmt.Fprintln(out, "Android app install: not built yet (run `make build-android` to enable).")
	}
}
