// SPDX-License-Identifier: Apache-2.0

package ledger

import (
	"errors"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/Smana/maku/internal/factory/runs"
)

const slackIntake = "system:slack-intake"

// Chat v5 §2.4: a linked human's chat run is one entry charging three keys, the fleet, the person
// and the chat principal, in one write; each key counts it.
func TestLedger_ReserveChargesFleetPersonAndSponsorAtomically(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(scheme()).WithObjects(ledgerWith(nil)).Build()
	rv := readLedger(t, c).ResourceVersion
	mine := Reservation{Principal: runs.PrincipalFactory, Person: alice, Sponsor: slackIntake, MaxMicroUSD: 1_500_000}
	if over, err := ReserveSponsored(t.Context(), c, "agent-system", now, "aaaaaaaa", mine, 25_000_000, 5_000_000, 10_000_000, false); err != nil || over != "" {
		t.Fatal(over, err)
	}
	cm := readLedger(t, c)
	if cm.Data[Reserved+"aaaaaaaa"] != `{"principal":"system:factory","person":"github:alice","sponsor":"system:slack-intake","maxMicroUSD":1500000}` {
		t.Fatalf("one entry naming all three: %v", cm.Data)
	}
	if rvNum(t, cm.ResourceVersion) != rvNum(t, rv)+1 {
		t.Fatalf("one write: %s → %s", rv, cm.ResourceVersion)
	}
	for _, p := range []string{runs.PrincipalFactory, alice, slackIntake} {
		if used, err := DayUsed(t.Context(), c, "agent-system", p, now); err != nil || used != 1_500_000 {
			t.Fatalf("%s: %d %v", p, used, err)
		}
	}
}

// Chat v5 §2.4: the caps are checked person, then sponsor, then fleet, so a refusal names the
// narrowest cap the run does not fit; in shadow the entry lands and the first over key is named.
func TestLedger_ReserveChecksPersonThenSponsorThenFleet(t *testing.T) {
	for name, c := range map[string]struct {
		spent   map[string]int64
		enforce bool
		err     error
		over    string
	}{
		"all fit":                  {spent: map[string]int64{alice: 3_000_000, slackIntake: 8_000_000}, enforce: true},
		"person over":              {spent: map[string]int64{alice: 4_000_000}, enforce: true, err: ErrPersonOverBudget, over: alice},
		"sponsor over":             {spent: map[string]int64{slackIntake: 9_000_000}, enforce: true, err: ErrSponsorOverBudget, over: slackIntake},
		"fleet over":               {spent: map[string]int64{runs.PrincipalFactory: 24_000_000}, enforce: true, err: ErrOverBudget, over: runs.PrincipalFactory},
		"person and sponsor over":  {spent: map[string]int64{alice: 5_000_000, slackIntake: 10_000_000}, enforce: true, err: ErrPersonOverBudget, over: alice},
		"sponsor and fleet over":   {spent: map[string]int64{slackIntake: 10_000_000, runs.PrincipalFactory: 25_000_000}, enforce: true, err: ErrSponsorOverBudget, over: slackIntake},
		"sponsor over, shadow":     {spent: map[string]int64{slackIntake: 9_000_000}, over: slackIntake},
		"another sponsor's spend":  {spent: map[string]int64{"system:ci": 10_000_000}, enforce: true},
		"another person's reserve": {spent: map[string]int64{"github:bob": 5_000_000}, enforce: true},
	} {
		t.Run(name, func(t *testing.T) {
			l := ledgerWith(nil)
			if err := SetSpentColumn(l, c.spent); err != nil {
				t.Fatal(err)
			}
			k := fake.NewClientBuilder().WithScheme(scheme()).WithObjects(l).Build()
			if err := StampMeter(t.Context(), k, "agent-system", now, time.Hour); err != nil {
				t.Fatal(err)
			}
			over, err := ReserveSponsored(t.Context(), k, "agent-system", now, "aaaaaaaa",
				Reservation{Principal: runs.PrincipalFactory, Person: alice, Sponsor: slackIntake, MaxMicroUSD: 1_500_000},
				25_000_000, 5_000_000, 10_000_000, c.enforce)
			if !errors.Is(err, c.err) || (c.err == nil && err != nil) || over != c.over {
				t.Fatalf("over %q err %v", over, err)
			}
			_, landed := readLedger(t, k).Data[Reserved+"aaaaaaaa"]
			if landed != (c.err == nil) {
				t.Fatalf("landed %v, err %v", landed, err)
			}
		})
	}
}

// Chat v5 §2.4: another chat run's reservation counts against the sponsor's day through its
// Sponsor key, though its person is someone else.
func TestLedger_ASponsorsReservationsHoldItsDay(t *testing.T) {
	held := `{"principal":"system:factory","person":"github:bob","sponsor":"system:slack-intake","maxMicroUSD":9000000}`
	c := fake.NewClientBuilder().WithScheme(scheme()).WithObjects(ledgerWith(map[string]string{"bbbbbbbb": held})).Build()
	if err := StampMeter(t.Context(), c, "agent-system", now, time.Hour); err != nil {
		t.Fatal(err)
	}
	_, err := ReserveSponsored(t.Context(), c, "agent-system", now, "aaaaaaaa",
		Reservation{Principal: runs.PrincipalFactory, Person: alice, Sponsor: slackIntake, MaxMicroUSD: 1_500_000},
		25_000_000, 5_000_000, 10_000_000, true)
	if !errors.Is(err, ErrSponsorOverBudget) {
		t.Fatalf("err %v", err)
	}
}

// Reserve, the two-key form, is the three-key form with no sponsor: a reservation without one
// reads and encodes as before.
func TestLedger_ReserveWithoutSponsorIsUnchanged(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(scheme()).WithObjects(ledgerWith(nil)).Build()
	if err := StampMeter(t.Context(), c, "agent-system", now, time.Hour); err != nil {
		t.Fatal(err)
	}
	mine := Reservation{Principal: runs.PrincipalFactory, Person: slackIntake, MaxMicroUSD: 1_500_000}
	if over, err := Reserve(t.Context(), c, "agent-system", now, "aaaaaaaa", mine, 25_000_000, 10_000_000, true); err != nil || over != "" {
		t.Fatal(over, err)
	}
	if got := readLedger(t, c).Data[Reserved+"aaaaaaaa"]; got != `{"principal":"system:factory","person":"system:slack-intake","maxMicroUSD":1500000}` {
		t.Fatalf("entry %s", got)
	}
}
