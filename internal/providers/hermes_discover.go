package providers

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// HermesHost is a Hermes server found on the user's tailnet.
type HermesHost struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Version string `json:"version"`
	ip      string
	dns     string
}

const hermesPort = "8377"

type tailscalePeer struct {
	HostName     string
	DNSName      string
	TailscaleIPs []string
	Online       bool
}

func tailscaleBinary() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	for _, p := range []string{"/usr/local/bin/tailscale", "/opt/homebrew/bin/tailscale", "/Applications/Tailscale.app/Contents/MacOS/Tailscale"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func tailscalePeers(ctx context.Context) ([]tailscalePeer, error) {
	bin := tailscaleBinary()
	if bin == "" {
		return nil, fmt.Errorf("Tailscale isn't installed on this computer")
	}
	out, err := exec.CommandContext(ctx, bin, "status", "--json").Output()
	if err != nil {
		return nil, fmt.Errorf("couldn't read Tailscale status: %w", err)
	}
	var st struct {
		Self tailscalePeer
		Peer map[string]tailscalePeer
	}
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, err
	}
	peers := []tailscalePeer{st.Self}
	for _, p := range st.Peer {
		if p.Online {
			peers = append(peers, p)
		}
	}
	return peers, nil
}

// probeHermes returns Hermes' version if a Hermes API server answers there.
func probeHermes(ctx context.Context, base string) (string, bool) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	var h struct {
		Platform string `json:"platform"`
		Version  string `json:"version"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&h) != nil || h.Platform != "hermes-agent" {
		return "", false
	}
	return h.Version, true
}

// DiscoverHermes checks every online machine on the tailnet for a Hermes API
// server on its default port.
//
// ponytail: default port only; add a port field if someone moves it.
func DiscoverHermes(ctx context.Context) ([]HermesHost, error) {
	peers, err := tailscalePeers(ctx)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	found := []HermesHost{}
	for _, p := range peers {
		if len(p.TailscaleIPs) == 0 {
			continue
		}
		wg.Add(1)
		go func(p tailscalePeer) {
			defer wg.Done()
			ip := p.TailscaleIPs[0]
			version, ok := probeHermes(ctx, "http://"+ip+":"+hermesPort)
			if !ok {
				return
			}
			dns := strings.TrimSuffix(p.DNSName, ".")
			host := ip
			if dns != "" {
				host = dns
			}
			// Use the SSH name the user already calls it by, when there is one.
			name := p.HostName
			if alias := sshTarget(ctx, ip, dns); alias != ip && alias != dns {
				name = alias
			}
			mu.Lock()
			found = append(found, HermesHost{Name: name, URL: "http://" + host + ":" + hermesPort, Version: version, ip: ip, dns: dns})
			mu.Unlock()
		}(p)
	}
	wg.Wait()
	return found, nil
}

// sshTarget picks how to SSH to a machine: a Host alias from ~/.ssh/config
// that points at it (so the right user and key are used), else its address.
func sshTarget(ctx context.Context, ip, dns string) string {
	home, _ := os.UserHomeDir()
	f, err := os.Open(filepath.Join(home, ".ssh", "config"))
	if err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 || !strings.EqualFold(fields[0], "host") {
				continue
			}
			for _, alias := range fields[1:] {
				if strings.ContainsAny(alias, "*?!") {
					continue
				}
				out, err := exec.CommandContext(ctx, "ssh", "-G", alias).Output()
				if err != nil {
					continue
				}
				for _, line := range strings.Split(string(out), "\n") {
					if h, ok := strings.CutPrefix(line, "hostname "); ok && (h == ip || (dns != "" && strings.EqualFold(h, dns))) {
						return alias
					}
				}
			}
		}
	}
	if dns != "" {
		return dns
	}
	return ip
}

// FetchHermesKey reads API_SERVER_KEY from ~/.hermes/.env on a Hermes
// machine found on the tailnet, over the user's own SSH. Only tailnet
// machines are accepted, so this never SSHes to an arbitrary address.
func FetchHermesKey(ctx context.Context, hermesURL string) (string, error) {
	u, err := url.Parse(hermesURL)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("that isn't a Hermes address")
	}
	hosts, err := DiscoverHermes(ctx)
	if err != nil {
		return "", err
	}
	var match *HermesHost
	for i, h := range hosts {
		if host := u.Hostname(); host == h.ip || strings.EqualFold(host, h.dns) {
			match = &hosts[i]
		}
	}
	if match == nil {
		return "", fmt.Errorf("no Hermes found at %s on your tailnet", u.Hostname())
	}
	target := sshTarget(ctx, match.ip, match.dns)
	sshCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(sshCtx, "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8", target,
		`grep -m1 '^API_SERVER_KEY=' ~/.hermes/.env`).Output()
	if err != nil {
		return "", fmt.Errorf("couldn't sign in to %s over SSH to read the key", target)
	}
	key := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "API_SERVER_KEY="))
	key = strings.Trim(key, `"'`)
	if key == "" {
		return "", fmt.Errorf("%s has no API_SERVER_KEY in ~/.hermes/.env", target)
	}
	return key, nil
}
