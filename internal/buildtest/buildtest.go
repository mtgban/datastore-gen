// Package buildtest builds a game's datastore end to end from the small
// fixture under the builder's testdata: the builder's own re-read holds the
// build to the game's invariants, the same inputs must give the same bytes,
// and the document must match a golden copy, so a change to what is
// published shows up as a diff. The same binary must then refuse the fixture
// twice: listed again and again, and against a baseline that held more.
//
// The builder is the binary, built and run as the publish runs it, with
// every upstream pinned to a file and a dead proxy in its environment, so a
// fetch the fixture forgot to pin stops the builder and fails the test
// instead of reaching out, or retrying and carrying on without it.
package buildtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

var update = flag.Bool("update", false, "rewrite testdata/golden.json from this build")

// Golden is where every fixture keeps the document it is expected to build.
const Golden = "testdata/golden.json"

// deadProxy is where a fetch the fixture did not pin is sent: nothing
// listens on the discard port, and the builder is stopped the moment it
// tries.
const (
	deadProxyAddress = "127.0.0.1:9"
	deadProxy        = "http://" + deadProxyAddress
)

// Run builds the game from testdata/tcgplayer-catalog.json and the upstream
// flags given, which pin every upstream to a file under testdata, twice, and
// compares the build to the golden copy. Then it demands the refusals of
// checkRefusals.
func Run(t *testing.T, game string, upstreams ...string) {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, game)
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command to build the builder with")
	}
	trackSource(t)
	if out, err := exec.Command(gobin, "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	args := append([]string{"-tcg-catalog", "testdata/tcgplayer-catalog.json"}, upstreams...)
	first := holdDate(t, runBuilder(t, binary, game, append(args, "-o", filepath.Join(dir, "first.json"))))
	second := holdDate(t, runBuilder(t, binary, game, append(args, "-o", filepath.Join(dir, "second.json"))))
	if !bytes.Equal(first, second) {
		t.Error("two builds of the same inputs differ")
	}
	checkGolden(t, first)
	checkRefusals(t, dir, binary, game, upstreams)
}

// trackSource lists the directories the builder's source is in. go test
// reruns a cached test when a file it opened moved or its own binary did,
// and an edit to main, which no test calls, moves neither.
func trackSource(t *testing.T) {
	t.Helper()
	for _, root := range []string{".", "../../internal"} {
		if err := filepath.WalkDir(root, func(_ string, _ fs.DirEntry, err error) error { return err }); err != nil {
			t.Fatal(err)
		}
	}
}

// cardType is the product type every game's catalog files its singles under.
const cardType = "Cards"

// checkRefusals runs the builder twice where it may not publish: on a catalog
// listing every single again and again, which its re-read refuses, and on the
// fixture itself against a baseline holding 20 more sealed products, which
// the guard does. Lorcana and Riftbound wire both into a tail of their own.
func checkRefusals(t *testing.T, dir, binary, game string, upstreams []string) {
	t.Helper()
	build := func(name string, products []tcgplayer.Product, flags ...string) (output, said string, err error) {
		catalog := readCatalog(t)
		catalog.Products = append(catalog.Products, products...)
		data, err := json.Marshal(catalog)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name+"-catalog.json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		output = filepath.Join(dir, name+".json")
		said, err = execBuilder(t, binary, game,
			slices.Concat([]string{"-tcg-catalog", path}, upstreams, flags, []string{"-o", output}))
		return output, said, err
	}
	refused := func(name, want string, products []tcgplayer.Product, flags ...string) {
		t.Helper()
		output, said, err := build(name, products, flags...)
		if err == nil || !strings.Contains(said, want) {
			t.Errorf("%s: %s exited with %v, want a refusal saying %q\n%s", name, game, err, want, said)
		}
		if _, err := os.Stat(output); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %s wrote the build it refused", name, game)
		}
	}
	refused("relisted", "pairs of products wear one identity, more than a double listing explains",
		relisted(t, func(p tcgplayer.Product) bool { return p.ProductType == cardType }, 8))

	larger, said, err := build("larger", relisted(t, func(p tcgplayer.Product) bool { return p.ProductType != cardType }, 20))
	if err != nil {
		t.Fatalf("%s refused the baseline: %v\n%s", game, err, said)
	}
	refused("smaller", "against: refusing to publish: ", nil, "-against", larger)
}

// relisted is every product of the fixture's catalog that keep names, times
// more, each listing under a product id of its own.
func relisted(t *testing.T, keep func(tcgplayer.Product) bool, times int) []tcgplayer.Product {
	t.Helper()
	var out []tcgplayer.Product
	for range times {
		for _, product := range readCatalog(t).Products {
			if !keep(product) {
				continue
			}
			product.ProductID = 999000001 + len(out)
			for i := range product.Skus {
				product.Skus[i].ProductID = product.ProductID
			}
			out = append(out, product)
		}
	}
	return out
}

// readCatalog reads the fixture's catalog afresh, for a caller to change.
func readCatalog(t *testing.T) tcgplayer.CatalogDump {
	t.Helper()
	data, err := os.ReadFile("testdata/tcgplayer-catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog tcgplayer.CatalogDump
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatal(err)
	}
	return catalog
}

// runBuilder runs the built binary and returns what it wrote.
func runBuilder(t *testing.T, binary, game string, args []string) []byte {
	t.Helper()
	said, err := execBuilder(t, binary, game, args)
	if err != nil {
		lines := strings.Split(strings.TrimSpace(said), "\n")
		t.Fatalf("%s refused the build: %s\n%s: %v\n%s", game, lines[len(lines)-1],
			strings.Join(args, " "), err, said)
	}
	written, err := os.ReadFile(args[len(args)-1])
	if err != nil {
		t.Fatal(err)
	}
	return written
}

// execBuilder runs the built binary offline and returns its log and the
// error it exited with.
func execBuilder(t *testing.T, binary, game string, args []string) (string, error) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(),
		"HTTP_PROXY="+deadProxy, "HTTPS_PROXY="+deadProxy, "NO_PROXY=",
		"http_proxy="+deadProxy, "https_proxy="+deadProxy, "no_proxy=")
	stderr := &proxyWatch{cmd: cmd}
	cmd.Stderr = stderr
	err := cmd.Run()
	if line := stderr.reached(); line != "" {
		t.Fatalf("%s reached for the network: an upstream is not pinned\n%s", game, line)
	}
	return stderr.log.String(), err
}

// proxyWatch is a builder's log, which stops the builder the first time it
// reaches for the dead proxy: an upstream the fixture left unpinned. Some
// upstreams are optional, and a builder retrying one for fourteen seconds
// and carrying on without it would otherwise pass.
type proxyWatch struct {
	// log is a field rather than embedded: an embedded Buffer's ReadFrom
	// would let io.Copy fill it without ever calling Write.
	log     bytes.Buffer
	cmd     *exec.Cmd
	stopped bool
}

// Write keeps the log and stops the builder at the dead proxy.
func (w *proxyWatch) Write(p []byte) (int, error) {
	n, err := w.log.Write(p)
	if !w.stopped && bytes.Contains(w.log.Bytes(), []byte(deadProxyAddress)) {
		w.stopped = true
		_ = w.cmd.Process.Kill()
	}
	return n, err
}

// reached is the log line that names the dead proxy, "" where none does.
func (w *proxyWatch) reached() string {
	for line := range strings.Lines(w.log.String()) {
		if strings.Contains(line, deadProxyAddress) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// dateRe is meta.date, which is the first date key in the file because
// meta is encoded before data.
var dateRe = regexp.MustCompile(`"date":\s*"[^"]*"`)

// holdDate is a build with meta.date held still: the one part of a build
// that changes without its inputs, at midnight UTC.
func holdDate(t *testing.T, built []byte) []byte {
	t.Helper()
	at := dateRe.FindIndex(built)
	if at == nil {
		t.Fatal("no meta.date in the build")
	}
	return slices.Concat(built[:at[0]], []byte(`"date":"0000-00-00"`), built[at[1]:])
}

// rowWidth is the longest value the golden copy writes on one line: every
// card and sealed product fits, so a change to one is a one-line diff.
const rowWidth = 2000

// checkGolden compares the build with testdata/golden.json, laid out a row
// to a line, or rewrites it under -update.
func checkGolden(t *testing.T, built []byte) {
	t.Helper()
	var compact bytes.Buffer
	if err := json.Compact(&compact, built); err != nil {
		t.Fatal(err)
	}
	out := append(layOut(nil, compact.Bytes(), ""), '\n')
	if *update {
		if err := os.WriteFile(Golden, out, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	golden, err := os.ReadFile(Golden)
	if err != nil {
		t.Fatalf("%v; run go test -update to write it", err)
	}
	want, got := bytes.Split(golden, []byte("\n")), bytes.Split(out, []byte("\n"))
	for i := range max(len(want), len(got)) {
		if i >= len(want) || i >= len(got) || !bytes.Equal(want[i], got[i]) {
			t.Errorf("the build differs from %s at line %d:\n  want %s\n  got  %s\nrun go test -update and review the diff",
				Golden, i+1, line(want, i), line(got, i))
			return
		}
	}
}

// line is a document's line i, trimmed, "" past its end.
func line(lines [][]byte, i int) []byte {
	if i >= len(lines) {
		return nil
	}
	return bytes.TrimSpace(lines[i])
}

// layOut appends a compact JSON value on one line where it fits in rowWidth,
// and otherwise one member or element to a line, each laid out the same way.
func layOut(out, value []byte, pad string) []byte {
	if len(value) <= rowWidth || value[0] != '{' && value[0] != '[' {
		return append(out, value...)
	}
	out = append(out, value[0])
	for i, member := range members(value) {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, "\n"+pad+"  "...)
		if value[0] == '{' {
			colon := keyEnd(member)
			out = append(out, member[:colon+1]...)
			member = member[colon+1:]
		}
		out = layOut(out, member, pad+"  ")
	}
	return append(append(out, "\n"+pad...), value[len(value)-1])
}

// members splits a compact object or array into its top-level members.
func members(value []byte) [][]byte {
	var out [][]byte
	depth, start, quoted := 0, 1, false
	for i := 1; i < len(value)-1; i++ {
		switch c := value[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			depth--
		case c == ',' && depth == 0:
			out = append(out, value[start:i])
			start = i + 1
		}
	}
	if start < len(value)-1 {
		out = append(out, value[start:len(value)-1])
	}
	return out
}

// keyEnd is the colon that ends an object member's key.
func keyEnd(member []byte) int {
	for i := 1; i < len(member); i++ {
		switch member[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(member) - 1
}
