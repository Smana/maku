// SPDX-License-Identifier: Apache-2.0

package migrations

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
)

// The catalog room-broker migrate ships: twelve SQL files, sorted, five of them txmode none, and
// nothing else in FS. kustomization.yaml feeds the operator and is never read at run time; atlas.sum
// is embedded apart, for its per-file hashes alone (TestAtlasHashes). This test stays Docker-free
// on purpose, so it runs everywhere.
func TestEmbeddedMigrationCatalog(t *testing.T) {
	entries, err := fs.Glob(FS, "*")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range entries {
		if name == "atlas.sum" || name == "kustomization.yaml" {
			t.Fatalf("%s is embedded: migrate applies SQL files only", name)
		}
	}
	files, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	var names, versions, noTx []string
	for _, f := range files {
		names = append(names, f.Name)
		versions = append(versions, f.Version)
		if f.NoTx {
			noTx = append(noTx, f.Name)
		}
	}
	wantNames := []string{
		"20260927120000_rooms.sql", "20260929120000_verdicts.sql", "20261001120000_driver_queue.sql",
		"20261001130000_delivery_indexes.sql", "20261001140000_brief_index.sql", "20261005120000_approvals.sql",
		"20261005130000_approval_indexes.sql", "20261008120000_task_facts_index.sql", "20261023120000_webhooks.sql", "20261028120000_slack_links.sql",
		"20261105120000_approval_binding.sql", "20261108120000_approval_grants.sql",
		"20261108130000_policy_promotions.sql", "20261112120000_intent_samples.sql",
		"20261113120000_output_bundles.sql", "20261113130000_approval_digest.sql", "20261113140000_drill_reports.sql",
		"20261120120000_github_links.sql", "20261121120000_handoffs.sql", "20261123120000_query_indexes.sql",
		"20261124120000_policy_promotion_pull_requests.sql",
		"20261125120000_handoff_starts.sql", "20261126120000_run_screenshots.sql",
		"20261129120000_chat_seam.sql", "20261129130000_chat_threads_per_room.sql",
		"20261130120000_amendment_index.sql", "20261202120000_lessons.sql",
		"20261202130000_handoff_starts_without_lessons.sql", "20261210120000_lesson_votes.sql",
		"20261210130000_lesson_dormancy.sql", "20261211120000_tool_results_hash_index.sql",
		"20261212120000_run_skills.sql",
		"20261215120000_skill_stops.sql",
		"20261220120000_task_evidence.sql",
		"20261220130000_skill_recommendations.sql",
		"20261220140000_forked_from_index.sql",
		"20261221120000_task_evidence_detail.sql",
		"20261222120000_room_subscriptions.sql",
		"20261222130000_team_mentions.sql",
		"20261222140000_chat_multiplayer.sql",
		"20261223120000_capabilities.sql",
		"20261224120000_capability_audit_outbox.sql",
		"20261226120000_drop_slack_links.sql",
		"20261227214818_advice.sql",
		"20261228215702_advice_fine.sql",
		"20261229073000_advice_readiness.sql",
		"20261229080000_advice_fixes.sql",
		"20261229120000_advice_dm.sql",
		"20261231120000_handoff_slices.sql",
		"20270101100000_handoff_starts_step_up_shown.sql",
		"20270101120000_handoff_project.sql",
		"20270102120000_chat_dm_threads.sql",
	}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("files = %q, want %q", names, wantNames)
	}
	if !slices.IsSorted(versions) || versions[0] != "20260927120000" || versions[len(versions)-1] != "20270102120000" {
		t.Fatalf("versions = %q, want sorted 20260927120000 through 20270102120000", versions)
	}
	// The txmode-none files are the ones with CREATE INDEX CONCURRENTLY; a change here changes how
	// they are applied.
	wantNoTx := []string{"20260929120000_verdicts.sql", "20261001130000_delivery_indexes.sql",
		"20261001140000_brief_index.sql", "20261005130000_approval_indexes.sql", "20261008120000_task_facts_index.sql",
		"20261123120000_query_indexes.sql", "20261130120000_amendment_index.sql",
		"20261211120000_tool_results_hash_index.sql", "20261220140000_forked_from_index.sql"}
	if !slices.Equal(noTx, wantNoTx) {
		t.Fatalf("txmode none = %q, want %q", noTx, wantNoTx)
	}
}

// Every file carries its atlas.sum hash, the one the Atlas operator records for it: migrate adopts
// the operator's ledger only where the two agree.
func TestAtlasHashes(t *testing.T) {
	files, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if len(f.AtlasHash) != 44 || strings.HasPrefix(f.AtlasHash, "h1:") {
			t.Errorf("%s: AtlasHash %q, want atlas.sum's base64 SHA-256 without h1:", f.Name, f.AtlasHash)
		}
	}
	if got := files[0].AtlasHash; got != "2iHh9ofAjF9QEjy2L4Nk4qPz6GPfyTyceOP/Lg2nitE=" {
		t.Fatalf("the first file's hash = %q", got)
	}
}

// Every txmode-none migration carries only CONCURRENTLY index DDL (and never runs CREATE/DROP
// INDEX CONCURRENTLY inside a transactional file), and the tool_results hash index migration
// replaces events_tool_results with a bounded md5(payload->>'callId') expression.
func TestConcurrentIndexMigrationsLint(t *testing.T) {
	files, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	var sawHashMigration bool
	for _, f := range files {
		hasConcurrent := strings.Contains(strings.ToUpper(f.Body), "CONCURRENTLY")
		if hasConcurrent && !f.NoTx {
			t.Errorf("%s uses CONCURRENTLY without -- atlas:txmode none", f.Name)
		}
		if f.Name == "20261211120000_tool_results_hash_index.sql" {
			sawHashMigration = true
			for _, want := range []string{
				"DROP INDEX CONCURRENTLY IF EXISTS events_tool_results;",
				"CREATE INDEX CONCURRENTLY events_tool_results ON events (room_id, run_id, md5(payload->>'callId'))",
				"WHERE type = 'tool_result';",
			} {
				if !strings.Contains(f.Body, want) {
					t.Errorf("%s missing %q", f.Name, want)
				}
			}
		}
	}
	if !sawHashMigration {
		t.Fatal("20261211120000_tool_results_hash_index.sql not found in embedded catalog")
	}
}
