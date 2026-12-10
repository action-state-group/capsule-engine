// Command capsule-engine runs capsule-engine's Go evaluators for callers that
// are not Go. It has three commands:
//
//	capsule-engine admission evaluate --pack FILE [--pack-id ID --digest SHA256] [--input FILE] [--admit FILE]
//	capsule-engine admission validate --pack FILE [--pack-id ID --digest SHA256]
//	capsule-engine guard check [--pack ID] [--limits PROFILE.json] [--unchecked-caps PERIODS] < external-check-input.json
//
// (The Python package's console script is also named capsule-engine; its
// live-pack verbs, such as `packs validate`, are there, because the live
// pack loader is Python's.)
//
// It loads an admission pack (pack-definition.json), reads Inputs as JSON
// (the "input" of a conformance vector: conformance-vectors/admission/v0)
// from --input or stdin, and prints the decision as one JSON object.
//
// With --admit, the output also holds "admit": the decision as the body of
// an x-deal-v1 admit record, for the caller to seal in its own journal
// (capsule-engine#303). The file holds what only the caller has, as JSON:
// {"asks": [hex], "answers": [hex], "card_digest": hex}, the SHA-256 digests
// of its own ask and answer deal records of this admission and of the JCS
// bytes of the card document it read. The command draws the body's nonce
// from crypto/rand. "admit" is null for a decision without a tier (a NO),
// which is not sealed as an admit. "admits_deal" says whether an x-deal-v1
// agreement may cite the admit: true for GO, and for LIMIT at a tier that
// holds the deal's band; false for ASK, NO and any other LIMIT.
//
// Exit status: 0 when a decision was made, whatever its verdict (the
// verdict is in the output); 2 when it could not be: a usage error, an
// unreadable or refused pack, a pin that does not match, or unusable input.
// Nothing is printed to stdout in that case; the reason is one line on stderr.
//
// admission validate loads the pack exactly as admission evaluate does
// (admission.Load, or admission.LoadPinned with --pack-id and --digest) and
// decides nothing: exit 0 prints one JSON line {"kind":"admission",
// "pack_id":..., "definition_digest":...}, the SHA-256 of the pack's bytes;
// exit 2 prints nothing on stdout and the loader's refusal as one line on
// stderr. It reads only a compiled pack-definition.json: compiling a pack
// source, and the checks a source alone allows, are evidencebook-skills'
// pack_compile.py.
//
// Every refusal on stderr is one line: a line break in an error (the loader
// joins several refusals with one) reads "; ", and any other control
// character is escaped (oneLine).
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/action-state-group/capsule-engine/go/admission"
	"github.com/action-state-group/capsule-engine/go/canon"
)

const exitUnusable = 2

const usage = "usage: capsule-engine admission evaluate --pack FILE [--pack-id ID --digest SHA256] [--input FILE] [--admit FILE]" +
	" | capsule-engine admission validate --pack FILE [--pack-id ID --digest SHA256]" +
	" | capsule-engine guard check [--pack ID] [--limits PROFILE.json] [--unchecked-caps per_action,window] [--matched-capsule-id]"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	err := dispatch(args, stdin, stdout)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		// The usage line is printed as it is, with no "capsule-engine:".
		fmt.Fprintln(stderr, usage)
	default:
		fmt.Fprintln(stderr, "capsule-engine: "+oneLine(err.Error()))
	}
	return exitUnusable
}

// errUsage is a command line that names no command.
var errUsage = errors.New("usage")

func dispatch(args []string, stdin io.Reader, stdout io.Writer) error {
	switch {
	case len(args) >= 2 && args[0] == "guard" && args[1] == "check":
		return guardCheck(args[2:], stdin, stdout)
	case len(args) >= 2 && args[0] == "admission" && (args[1] == "evaluate" || args[1] == "validate"):
	default:
		return errUsage
	}
	fs := flag.NewFlagSet("admission "+args[1], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	packPath := fs.String("pack", "", "admission pack-definition.json")
	packID := fs.String("pack-id", "", "the pack_id the pack must have (with --digest)")
	digest := fs.String("digest", "", "the definition_digest the pack must have (with --pack-id)")
	var inputPath, admitPath *string
	if args[1] == "evaluate" {
		inputPath = fs.String("input", "", "inputs as JSON; stdin when empty or -")
		admitPath = fs.String("admit", "", "the caller's x-deal-v1 admit refs as JSON; prints the admit body")
	}
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %s", fs.Arg(0))
	}
	// A pin flag given with an empty value is refused, not read as no pin:
	// a caller whose pin expands to "" must not see an unpinned load pass.
	var emptyPin error
	fs.Visit(func(f *flag.Flag) {
		if (f.Name == "pack-id" || f.Name == "digest") && f.Value.String() == "" && emptyPin == nil {
			emptyPin = fmt.Errorf("--%s is empty", f.Name)
		}
	})
	if emptyPin != nil {
		return emptyPin
	}
	p, err := loadPack(*packPath, *packID, *digest)
	if err != nil {
		return err
	}
	if args[1] == "validate" {
		return validated(p, stdout)
	}
	return evaluate(p, *inputPath, *admitPath, stdin, stdout)
}

// loadPack reads the admission pack at path, pinned when packID and digest
// are given.
func loadPack(path, packID, digest string) (*admission.Pack, error) {
	if path == "" {
		return nil, errors.New("--pack is required")
	}
	if (packID == "") != (digest == "") {
		return nil, errors.New("--pack-id and --digest go together")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if packID != "" {
		return admission.LoadPinned(src, packID, digest)
	}
	return admission.Load(src)
}

// validated prints the pack the loader accepted, as admission validate's one
// JSON line.
func validated(p *admission.Pack, stdout io.Writer) error {
	out, err := json.Marshal(struct {
		Kind             string `json:"kind"`
		PackID           string `json:"pack_id"`
		DefinitionDigest string `json:"definition_digest"`
	}{"admission", p.ID, p.Digest})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, string(out))
	return err
}

// oneLine is msg as one line of text: a line break (with a carriage return
// before it, if any) reads "; ", and any other control character, C0, DEL,
// C1 or a Unicode line or paragraph separator, is escaped as \uXXXX. A
// refusal can carry text from the caller's file (a row id), and a pack the
// loader refuses for several reasons joins them with line breaks.
func oneLine(msg string) string {
	msg = strings.ReplaceAll(msg, "\r\n", "\n")
	var b strings.Builder
	for _, r := range msg {
		switch {
		case r == '\n':
			b.WriteString("; ")
		case r < 0x20 || (r >= 0x7f && r <= 0x9f) || r == '\u2028' || r == '\u2029':
			fmt.Fprintf(&b, "\\u%04x", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func evaluate(p *admission.Pack, inputPath, admitPath string, stdin io.Reader, stdout io.Writer) error {
	var (
		raw []byte
		err error
	)
	if inputPath == "" || inputPath == "-" {
		raw, err = io.ReadAll(stdin)
	} else {
		raw, err = os.ReadFile(inputPath)
	}
	if err != nil {
		return err
	}
	in, err := admission.DecodeInputs(raw)
	if err != nil {
		return err
	}
	var refs *admission.AdmitRefs
	if admitPath != "" {
		if refs, err = readAdmitRefs(admitPath); err != nil {
			return err
		}
	}
	out, err := encode(admission.Evaluate(p, in), refs)
	if err != nil {
		return err
	}
	_, err = stdout.Write(out)
	return err
}

// output is the decision as printed: the decision's own members, the pack it
// cites, and the admission_decision block (as JCS text) with its SHA-256,
// which is what the shared vectors compare.
type output struct {
	Verdict     string  `json:"verdict"`
	Source      string  `json:"source"`
	Tier        *string `json:"tier"`
	Band        *band   `json:"band"`
	Rows        []row   `json:"rows"`
	Asks        []ask   `json:"asks"`
	Pack        packRef `json:"pack"`
	Block       string  `json:"block"`
	BlockSHA256 string  `json:"block_sha256"`
	// Admit is the x-deal-v1 admit body, present only with --admit: null
	// for a decision without a tier. AdmitsDeal, also only with --admit,
	// says whether an agreement may cite it: GO, or LIMIT at a tier that
	// holds the deal.
	Admit      json.RawMessage `json:"admit,omitempty"`
	AdmitsDeal *bool           `json:"admits_deal,omitempty"`
}

type band struct {
	Currency string `json:"currency"`
	Decade   int    `json:"decade"`
}

type row struct {
	Row         string `json:"row"`
	Result      string `json:"result"`
	Effect      string `json:"effect"`
	Count       *int64 `json:"count,omitempty"`
	Denominator *int64 `json:"denominator,omitempty"`
	// Reason is the block row's reason, such as no_dispute_tally on a
	// card.disputes_against row whose verified card carries no tally.
	Reason string `json:"reason,omitempty"`
}

type ask struct {
	Row        string `json:"row"`
	Derivation string `json:"derivation"`
	DeadlineS  int64  `json:"deadline_s"`
}

type packRef struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
}

func encode(d admission.Decision, refs *admission.AdmitRefs) ([]byte, error) {
	jcs, err := canon.JCS(d.Block())
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(jcs))
	o := output{Verdict: d.Verdict, Source: d.Source, Rows: []row{}, Asks: []ask{},
		Pack: packRef{ID: d.Pack.ID, Digest: d.Pack.Digest}, Block: jcs, BlockSHA256: hex.EncodeToString(sum[:])}
	if d.Tier != "" {
		o.Tier = &d.Tier
	}
	if d.Band != nil {
		o.Band = &band{Currency: d.Band.Currency, Decade: d.Band.Decade}
	}
	for _, r := range d.Rows {
		o.Rows = append(o.Rows, row{Row: r.Row, Result: r.Result, Effect: r.Effect, Count: r.Count, Denominator: r.Denominator, Reason: r.Reason})
	}
	for _, a := range d.Asks {
		o.Asks = append(o.Asks, ask{Row: a.Row, Derivation: a.Derivation, DeadlineS: a.DeadlineS})
	}
	if refs != nil {
		o.AdmitsDeal = &d.AdmitsDeal
		body, err := d.Admit(*refs)
		switch {
		case errors.Is(err, admission.ErrNoTier):
			o.Admit = json.RawMessage("null")
		case err != nil:
			return nil, err
		default:
			s, err := canon.JCS(body)
			if err != nil {
				return nil, err
			}
			o.Admit = json.RawMessage(s)
		}
	}
	b, err := json.Marshal(o)
	return append(b, '\n'), err
}

// admitFile is the --admit file: the members of the admit body only the
// caller holds.
type admitFile struct {
	Asks       []string `json:"asks"`
	Answers    []string `json:"answers"`
	CardDigest string   `json:"card_digest"`
}

// readAdmitRefs reads the --admit file, refusing unknown members and a
// missing one, and draws a fresh nonce for the body.
func readAdmitRefs(path string) (*admission.AdmitRefs, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f admitFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("--admit: %w", err)
	}
	// Anything after the one object, even a stray ] or }, is refused:
	// Decoder.More reports only whether an array or object continues.
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("--admit: more than one JSON value")
	}
	if f.Asks == nil || f.Answers == nil || f.CardDigest == "" {
		return nil, errors.New("--admit: asks, answers and card_digest are required")
	}
	var n [32]byte
	if _, err := rand.Read(n[:]); err != nil {
		return nil, err
	}
	return &admission.AdmitRefs{Asks: f.Asks, Answers: f.Answers, CardDigest: f.CardDigest, Nonce: hex.EncodeToString(n[:])}, nil
}
