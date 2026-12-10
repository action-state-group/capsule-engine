package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/action-state-group/capsule-engine/go/guard/external"
)

// guard check: one external-check-input/v0 on stdin, one
// external-check-result/v0 on stdout. It is a deal profile's rules checker
// (capsulectl `profile update --rules-checker`) for the embedded packs: the
// record and its history are checked with the Go guard and each rule becomes
// one finding. The evaluation, with the schema validation of the input and the
// result, is guard/external's Check, so a result that does not validate is
// never printed.
//
// Exit status as for the other commands: 0 when a result was printed,
// whatever its verdict; 2 otherwise, with nothing on stdout and one line on
// stderr that names no value from the input: a decode or check failure says
// which step refused and nothing of the record.
//
// The checker is one self-contained binary (capsulectl copies the
// executable alone): the packs and the schemas are embedded, nothing is read
// from beside it. It applies the pack's own limits, and a person's own when
// the host passes --limits (see guardCheckUsage).

// --pack names an embedded pack id (for example asg/everyday/0.3.10); without
// it the pack follows the input's rules_pin, else its party_role (buyer or
// none asg/everyday/0.3.10, seller asg/seller/0.1.5).
//
// --limits names a policy-profile/v0 file: the limits a person set, already
// in force (the host applies any cooling-off before it writes the file). The
// entry for the chosen pack is laid over the pack as the Go guard's
// WithOperatorLimits (caps, marked " you set") and WithProfile (the rest)
// do, so the result equals a host that applies the profile itself. Entries
// for other packs are ignored. " you set" is the host's word: the checker
// cannot know a person set the file and does not attest to it, so the flag's
// help says "limits the host says the person set".
// A passing result reads the same with or without --limits (" you set" shows
// only on a finding), so the host, not the result, is the record that a
// person's limits were checked; no page or receipt may imply a clean result
// shows they were applied.
//
// --unchecked-caps names the caps periods (per_action, window) the host says
// the person set no limit for. Such a period is not compared: it gets no
// finding (never a pass), and a failing finding on the other period is as it
// was. Without the flag every period keeps the person's limit or the pack's
// default, exactly as before. It is refused for a period the --limits file
// also sets. The flag is the host's word, as --limits is.
//
// --matched-capsule-id adds matched_capsule_id to dedupe's finding for a
// repeat in another deal: the earlier record's id from the history the host
// sent, so it can show the person which deal that is. It is local only: the
// host never seals it, puts it in a reason or sends it to a counterparty.
// Without the flag the output has no such member, which a host with an older
// closed schema would refuse.
const guardCheckUsage = "usage: capsule-engine guard check [--pack ID] [--limits PROFILE.json] [--unchecked-caps per_action,window] [--matched-capsule-id] < external-check-input.json"

func guardCheck(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("guard check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	packID := fs.String("pack", "", "an embedded pack id")
	limitsFile := fs.String("limits", "", "a policy-profile/v0 file of limits the host says the person set")
	unchecked := fs.String("unchecked-caps", "", "caps periods the host says the person set no limit for, left unchecked: per_action, window, or both comma-separated")
	matchedID := fs.Bool("matched-capsule-id", false, "add the matched record's capsule id to dedupe's repeat in another deal (local only)")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return errors.New(guardCheckUsage)
	}
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return fmt.Errorf("read stdin: %w", err)
	}
	var limits []byte
	if *limitsFile != "" {
		// The file is opened only once the input and the pack are accepted. An
		// empty profile is refused at exactly that step, so any other refusal
		// of one comes first.
		if _, err := external.Check(raw, *packID, []byte{}, nil); !errors.Is(err, external.ErrLimitsProfile) {
			return err
		}
		if limits, err = os.ReadFile(*limitsFile); err != nil {
			return errors.New("the limits file cannot be read")
		}
	}
	var periods []string
	if *unchecked != "" {
		periods = strings.Split(*unchecked, ",")
	}
	var opts []external.Option
	if *matchedID {
		opts = append(opts, external.WithMatchedCapsuleID())
	}
	res, err := external.Check(raw, *packID, limits, periods, opts...)
	if err != nil {
		return err
	}
	out, err := json.Marshal(res)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, string(out))
	return err
}
