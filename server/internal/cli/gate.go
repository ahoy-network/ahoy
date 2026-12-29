package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The network of a bot belongs to another container, its gate, which closes it
// before the bot starts. The bot has no capability to open it again, and
// nothing changes in the firewall of the machine. A gate is not restarted by
// docker: without it the bot has no network, instead of an open one.
const (
	gateImage = "ahoy-gate:1"
	gateFile  = "FROM alpine:3.21\nRUN apk add --no-cache iptables ip6tables socat\n"
	// gateScript takes the rules, those of IPv6, and the port of a server that is
	// in this same machine, which the bot finds in its own localhost.
	gateScript = `set -e
printf '%s' "$1" | iptables-restore
if [ -e /proc/net/if_inet6 ]; then printf '%s' "$2" | ip6tables-restore; fi
if [ -n "$3" ]; then
  host=$(awk '$2 == "host.docker.internal" && $1 !~ /:/ { print $1; exit }' /etc/hosts)
  iptables -I OUTPUT 1 -d "$host" -p tcp --dport "$3" -j ACCEPT
  touch /run/ready
  exec socat "TCP-LISTEN:$3,bind=127.0.0.1,fork,reuseaddr" "TCP4:$host:$3"
fi
touch /run/ready
exec sleep infinity
`
	gateWithin = 30 * time.Second

	rulesV6 = "*filter\n:INPUT DROP [0:0]\n:FORWARD DROP [0:0]\n:OUTPUT DROP [0:0]\n-A INPUT -i lo -j ACCEPT\n-A OUTPUT -o lo -j ACCEPT\nCOMMIT\n"
)

// notInternet are the addresses that are not of the internet: private networks,
// the machine itself and, in a cloud, the service that gives credentials.
var notInternet = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.168.0.0/16", "198.18.0.0/15", "224.0.0.0/4", "240.0.0.0/4",
}

// opening is a place outside of the internet that bots may reach.
type opening struct {
	to   netip.Prefix
	port uint16 // zero for all
}

// openings reads a list such as "10.0.0.5:5432, 10.1.0.0/16".
func openings(list string) ([]opening, error) {
	var out []opening
	for _, one := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' }) {
		var o opening
		if at, err := netip.ParseAddrPort(one); err == nil {
			o = opening{netip.PrefixFrom(at.Addr(), at.Addr().BitLen()), at.Port()}
		} else if to, err := netip.ParsePrefix(one); err == nil {
			o.to = to.Masked()
		} else if to, err := netip.ParseAddr(one); err == nil {
			o.to = netip.PrefixFrom(to, to.BitLen())
		}
		if !o.to.IsValid() || !o.to.Addr().Is4() {
			return nil, fmt.Errorf("%q must be an IPv4 address, such as 10.0.0.5, 10.0.0.5:5432 or 10.1.0.0/16", one)
		}
		out = append(out, o)
	}
	return out, nil
}

// gateRules let a bot reach the internet and what is in open, and nothing else.
// Names are asked to whoever the machine asks, which may be in a private
// network.
func gateRules(open []opening, own []netip.Addr) string {
	var b strings.Builder
	b.WriteString("*filter\n:INPUT DROP [0:0]\n:FORWARD DROP [0:0]\n:OUTPUT DROP [0:0]\n")
	for _, chain := range []string{"INPUT -i", "OUTPUT -o"} {
		b.WriteString("-A " + chain + " lo -j ACCEPT\n")
	}
	for _, chain := range []string{"INPUT", "OUTPUT"} {
		b.WriteString("-A " + chain + " -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT\n")
	}
	b.WriteString("-A OUTPUT -p udp --dport 53 -j ACCEPT\n-A OUTPUT -p tcp --dport 53 -j ACCEPT\n")
	for _, o := range open {
		b.WriteString("-A OUTPUT -d " + o.to.String())
		if o.port != 0 {
			b.WriteString(" -p tcp --dport " + strconv.Itoa(int(o.port)))
		}
		b.WriteString(" -j ACCEPT\n")
	}
	closed := notInternet
	for _, a := range own {
		closed = append(closed[:len(closed):len(closed)], a.String()+"/32")
	}
	for _, net := range closed {
		b.WriteString("-A OUTPUT -d " + net + " -j REJECT --reject-with icmp-admin-prohibited\n")
	}
	b.WriteString("-A OUTPUT -j ACCEPT\nCOMMIT\n")
	return b.String()
}

func gateOf(bot string, n int) string { return containerOf(bot, n) + "-net" }

// readyGate prepares what every gate needs.
func (d *dockerPlace) readyGate(ctx context.Context) error {
	if _, err := d.run(ctx, nil, nil, "image", "inspect", "--format", "{{.Id}}", gateImage); missing(err) {
		if _, err := d.run(ctx, strings.NewReader(gateFile), nil, "build", "--tag", gateImage, "-"); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	raw, err := d.run(ctx, nil, nil, "run", "--rm", "--network", "host", "--cap-drop", "ALL", gateImage, "ip", "-4", "-o", "addr", "show")
	if err != nil {
		return err
	}
	d.own = ownAddresses(raw)
	return nil
}

// ownAddresses are those of the machine, from what `ip -o addr` prints.
func ownAddresses(raw string) []netip.Addr {
	var out []netip.Addr
	words := strings.Fields(raw)
	for i, word := range words {
		if word != "inet" || i+1 == len(words) {
			continue
		}
		if p, err := netip.ParsePrefix(words[i+1]); err == nil && !p.Addr().IsLoopback() {
			out = append(out, p.Addr())
		}
	}
	return out
}

// raise puts the gate of an environment, and returns once it is closed.
func (d *dockerPlace) raise(ctx context.Context, bot string, n int) error {
	at, err := url.Parse(d.server)
	if err != nil {
		return err
	}
	port := at.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[at.Scheme]
	}
	open, here := d.allow, ""
	if loopback(at.Hostname()) {
		here = port
	} else {
		p, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return err
		}
		found, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", at.Hostname())
		if err != nil {
			return fmt.Errorf("the address of Ahoy cannot be found: %w", err)
		}
		for _, a := range found {
			a = a.Unmap()
			open = append(open[:len(open):len(open)], opening{netip.PrefixFrom(a, a.BitLen()), uint16(p)})
		}
	}
	name := gateOf(bot, n)
	_, err = d.run(ctx, nil, nil, "run", "--detach", "--init", "--name", name, "--network", defaultNetwork, "--add-host", "host.docker.internal:host-gateway",
		"--label", labelTeam+"="+d.team, "--label", labelGate+"="+bot,
		"--read-only", "--tmpfs", "/run", "--cap-drop", "ALL", "--cap-add", "NET_ADMIN", "--cap-add", "NET_RAW", "--security-opt", "no-new-privileges",
		"--memory", "64m", "--pids-limit", "256", "--log-driver", "local",
		gateImage, "sh", "-c", gateScript, "gate", gateRules(open, d.own), rulesV6, here)
	if err != nil {
		return err
	}
	within, cancel := context.WithTimeout(ctx, gateWithin)
	defer cancel()
	if _, err := d.run(within, nil, nil, "exec", name, "sh", "-c", "until [ -e /run/ready ]; do sleep 0.1; done"); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		said, _ := d.logOf(ctx, name)
		return errors.New("the network of the bot could not be closed, so it was not started: " + strings.TrimSpace(said))
	}
	return nil
}
