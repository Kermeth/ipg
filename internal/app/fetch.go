package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"

	"ipg/internal/portrait"
)

// fetchTimeout bounds one image download, connection to last byte.
const fetchTimeout = 30 * time.Second

// errNotPublic refuses an address on this machine or its network.
var errNotPublic = fmt.Errorf("not a public address")

// notPublic are special-use ranges that net.IP's own tests miss: shared address space (CGNAT,
// and Tailscale's tailnet), "this network", IETF protocol assignments, benchmarking,
// documentation, reserved, and the NAT64 prefixes, which can wrap a private IPv4 address.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// publicIP says an address is on the open internet: not loopback, private, link-local,
// multicast, unspecified or any other special-use range. A card is a stranger's file, and its
// links must not reach this machine (the model server listens on localhost), the local
// network, or a private overlay network such as a tailnet.
func publicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	for _, p := range notPublic {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

// publicClient follows only https, and checks every address it actually connects to, so a
// redirect or a name that resolves somewhere private is refused too.
var publicClient = &http.Client{
	Timeout: fetchTimeout,
	Transport: &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout: 10 * time.Second,
			Control: func(network, address string, _ syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return err
				}
				if ip := net.ParseIP(host); ip == nil || !publicIP(ip) {
					return errNotPublic
				}
				return nil
			},
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 5 {
			return fmt.Errorf("redirect refused")
		}
		return nil
	},
}

// fetchImage downloads one image a card links to: https only, at most portrait.MaxInput bytes.
// What comes back is not trusted to be an image; the caller decodes it.
func fetchImage(ctx context.Context, link string) ([]byte, error) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("not an https link")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ipg")
	req.Header.Set("Accept", "image/*")
	res, err := publicClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, portrait.MaxInput+1))
	if err != nil {
		return nil, err
	}
	if len(data) > portrait.MaxInput {
		return nil, fmt.Errorf("image is over %d bytes", portrait.MaxInput)
	}
	return data, nil
}
