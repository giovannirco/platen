package wsd_test

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/testutil"
	"github.com/giovannirco/platen/internal/wsd"
)

func listen(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func anyAddr(netip.Addr) bool { return true }

func TestProbeFindsAScanner(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	to := fake.ListenDiscovery(t)
	found, err := wsd.Probe(context.Background(), listen(t), to, anyAddr, 500*time.Millisecond, 64)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("found %+v, want the one scanner once", found)
	}
	f := found[0]
	if f.Addr != netip.MustParseAddr("127.0.0.1") || f.Endpoint != "urn:uuid:cfe92100-67c4-11d4-a45f-ac1826000001" || len(f.XAddrs) != 1 || !strings.HasSuffix(f.XAddrs[0], "/WSD/DEVICE") {
		t.Errorf("found %+v", f)
	}
}

var reMessageID = regexp.MustCompile(`<wsa:MessageID>([^<]+)</wsa:MessageID>`)

// responder answers each probe with the given answers, in which RELATES is
// replaced by the probe's message id.
func responder(t *testing.T, answers ...string) *net.UDPAddr {
	t.Helper()
	conn := listen(t)
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 65536)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			m := reMessageID.FindSubmatch(buf[:n])
			if m == nil || !bytes.Contains(buf[:n], []byte("<wsd:Types>wsdp:Device</wsd:Types>")) {
				continue
			}
			for _, a := range answers {
				_, _ = conn.WriteTo([]byte(strings.ReplaceAll(a, "RELATES", string(m[1]))), from)
			}
		}
	}()
	return conn.LocalAddr().(*net.UDPAddr)
}

func TestProbeReadsOnlyAnswersToItself(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	// Each answer comes from a device of its own, so only the filters keep
	// them out.
	device := func(n int, relatesTo string) string {
		return strings.Replace(fake.ProbeMatch(relatesTo), "ac1826000001", fmt.Sprintf("ac18260000%02d", n), 1)
	}
	printer := strings.Replace(device(2, "RELATES"), "wscn:ScanDeviceType ", "", 1)
	huge := strings.Replace(device(3, "RELATES"), "<wsd:MetadataVersion>", strings.Repeat(" ", 7000)+"<wsd:MetadataVersion>", 1)
	noAddrs := regexp.MustCompile(`<wsd:XAddrs>[^<]*</wsd:XAddrs>`).ReplaceAllString(device(4, "RELATES"), "")
	to := responder(t, device(1, "urn:uuid:someone-else"), printer, huge, noAddrs, "not xml", device(5, "RELATES"), device(5, "RELATES"))
	found, err := wsd.Probe(context.Background(), listen(t), to, anyAddr, 500*time.Millisecond, 64)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("found %+v, want only the scanner that answered this probe, once", found)
	}

	found, err = wsd.Probe(context.Background(), listen(t), to, func(netip.Addr) bool { return false }, 300*time.Millisecond, 64)
	if err != nil || len(found) != 0 {
		t.Errorf("answers from an address not accepted: %+v, %v", found, err)
	}
}

func TestProbeStopsAtTheLimit(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	to := fake.ListenDiscovery(t)
	start := time.Now()
	found, err := wsd.Probe(context.Background(), listen(t), to, anyAddr, 5*time.Second, 1)
	if err != nil || len(found) != 1 {
		t.Fatalf("found %+v, %v", found, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("the probe waited %v after its first answer", time.Since(start))
	}
}

func TestProbeEndsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := wsd.Probe(ctx, listen(t), responder(t), anyAddr, 5*time.Second, 64); err == nil {
		t.Error("a cancelled probe succeeded")
	}
}

func wsdURL(to *net.UDPAddr) string { return "wsd://127.0.0.1:" + strconv.Itoa(to.Port) }

func TestAWSDAddressIsResolvedToTheScanService(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	c := newClient(t, wsdURL(fake.ListenDiscovery(t)))
	// The device names itself epson-wsd.invalid in every address; the client
	// must keep to the address it was given.
	caps, err := c.Capabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if caps.MakeAndModel != "EPSON L3270 Series" {
		t.Errorf("capabilities %+v", caps)
	}
	if _, err := c.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Get", "GetScannerElements", "GetScannerElements"}; !slices.Equal(fake.Actions, want) || fake.Probes() != 1 {
		t.Errorf("requests %v after %d probes, want %v after one", fake.Actions, fake.Probes(), want)
	}
}

func TestAScannerSwitchedOnLaterIsFound(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	fake.SetSilent(true)
	c := newClient(t, wsdURL(fake.ListenDiscovery(t)))
	if _, err := c.Capabilities(context.Background()); err == nil || !strings.Contains(err.Error(), "UDP port") {
		t.Fatalf("a scanner that is off: %v", err)
	}
	fake.SetSilent(false)
	if _, err := c.Capabilities(context.Background()); err != nil {
		t.Fatalf("once it is on: %v", err)
	}
}

func TestTheScanServiceIsLookedUpAgainAfterAFailure(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	c := newClient(t, wsdURL(fake.ListenDiscovery(t)))
	if _, err := c.Capabilities(context.Background()); err != nil {
		t.Fatal(err)
	}
	fake.Close()
	for range 2 {
		if fake.Probes() != 1 {
			t.Errorf("%d probes before the scanner stopped answering, want one", fake.Probes())
		}
		if _, err := c.Status(context.Background()); err == nil {
			t.Fatal("a scanner that is gone answered")
		}
	}
	if fake.Probes() < 2 {
		t.Error("the scanner was not looked for again after it stopped answering")
	}
}

func TestWSDAddressesTakeNoPath(t *testing.T) {
	for _, u := range []string{"wsd://192.168.1.50/WDP/SCAN", "wsd://user@192.168.1.50", "wsd://192.168.1.50?x=1"} {
		if _, err := wsd.New(u, wsd.Options{}); err == nil {
			t.Errorf("New(%q) accepted", u)
		}
	}
	if _, err := wsd.New("wsd://[fd00::5]", wsd.Options{}); err != nil {
		t.Errorf("an IPv6 address: %v", err)
	}
}

func TestAConfiguredScannerIsKnownByItsMetadata(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	fake.ProbeTypes = "wsdp:Device wprt:PrintDeviceType"
	if _, err := newClient(t, wsdURL(fake.ListenDiscovery(t))).Capabilities(context.Background()); err != nil {
		t.Fatalf("a scanner that lists only its printer type: %v", err)
	}

	printer := testutil.NewWSDScanner(t)
	printer.ProbeTypes, printer.NoScanService = "wsdp:Device wprt:PrintDeviceType", true
	if _, err := newClient(t, wsdURL(printer.ListenDiscovery(t))).Capabilities(context.Background()); err == nil || !strings.Contains(err.Error(), "no scan service") {
		t.Fatalf("a printer without a scanner: %v", err)
	}
}

// onPort80 is an HTTP client for which the device at 127.0.0.1 port 80 is srv.
func onPort80(srv net.Listener) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "127.0.0.1:80" {
			addr = srv.Addr().String()
		}
		return new(net.Dialer).DialContext(ctx, network, addr)
	}}}
}

func TestAScannerWhoseUDPAnswersAreLostIsFoundOverHTTP(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	fake.SetSilent(true)
	c, err := wsd.New(wsdURL(fake.ListenDiscovery(t)), wsd.Options{HTTPClient: onPort80(fake.Listener)})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := c.Capabilities(context.Background()); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited > 2500*time.Millisecond {
		t.Errorf("found after %v; the answer over HTTP should not wait for UDP", waited)
	}
	if want := []string{"Probe", "Get", "GetScannerElements"}; !slices.Equal(fake.Actions, want) {
		t.Errorf("requests %v, want %v", fake.Actions, want)
	}
}

func TestAnHTTPProbeThatHangsDoesNotHoldUpTheAnswer(t *testing.T) {
	t.Parallel()
	hanging := listenTCP(t)
	c, err := wsd.New(wsdURL(responder(t)), wsd.Options{HTTPClient: onPort80(hanging)})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := c.Capabilities(context.Background()); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Errorf("a device that answers nothing: %v", err)
	}
	if waited := time.Since(start); waited > 10*time.Second {
		t.Errorf("gave up after %v", waited)
	}
}

// listenTCP accepts connections and never answers.
func listenTCP(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestAScannerIsPreferredToAPrinterThatAnswersFirst(t *testing.T) {
	fake, printer := testutil.NewWSDScanner(t), testutil.NewWSDScanner(t)
	printer.ProbeTypes, printer.NoScanService = "wsdp:Device wprt:PrintDeviceType", true
	first := strings.ReplaceAll(printer.ProbeMatch("RELATES"), "ac1826000001", "ac1826000002")
	c := newClient(t, wsdURL(responder(t, first, fake.ProbeMatch("RELATES"))))
	if _, err := c.Capabilities(context.Background()); err != nil {
		t.Fatalf("a printer answered before the scanner: %v", err)
	}
	if len(printer.Actions) != 0 {
		t.Errorf("the printer was asked %v although a scanner answered", printer.Actions)
	}
}

func TestASecondScannerIsTriedWhenTheFirstHasNoScanService(t *testing.T) {
	fake, broken := testutil.NewWSDScanner(t), testutil.NewWSDScanner(t)
	broken.NoScanService = true
	first := strings.ReplaceAll(broken.ProbeMatch("RELATES"), "ac1826000001", "ac1826000002")
	c := newClient(t, wsdURL(responder(t, first, fake.ProbeMatch("RELATES"))))
	if _, err := c.Capabilities(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestALongScanServiceAddressIsIgnored(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	srv := device(t, http.StatusOK, `<Envelope><Body><Metadata><MetadataSection><Relationship><Hosted><EndpointReference><Address>http://x/`+
		strings.Repeat("a", 100000)+`</Address></EndpointReference><Types>ScannerServiceType</Types></Hosted></Relationship></MetadataSection></Metadata></Body></Envelope>`)
	match := regexp.MustCompile(`<wsd:XAddrs>[^<]*</wsd:XAddrs>`).ReplaceAllString(fake.ProbeMatch("RELATES"), "<wsd:XAddrs>"+srv+"</wsd:XAddrs>")
	_, err := newClient(t, wsdURL(responder(t, match))).Capabilities(context.Background())
	if err == nil || !strings.Contains(err.Error(), "names no scan service") {
		t.Errorf("an address of 100,000 characters: %.200v", err)
	}
}
