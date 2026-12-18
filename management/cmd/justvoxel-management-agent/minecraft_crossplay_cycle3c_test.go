package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCycle3CNetworkTranslation(t *testing.T) {
	for _, software := range []string{"fabric", "neoforge"} {
		t.Run(software, func(t *testing.T) {
			t.Parallel()
			store, _, configs := instanceRuntimeFixture(t)
			b := &instanceRuntimeBackend{store: store, root: t.TempDir(), quadlets: t.TempDir(), slices: t.TempDir()}
			for _, dir := range []string{b.quadlets, b.slices} {
				if err := os.Chmod(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			c := configs[0]
			c.Software, c.Version, c.LoaderVersion = software, "33.5.1", "50.3.7"
			c.BedrockPort, c.BedrockEnabled, c.Translation = 19143, true, strings.Repeat("a", 64)
			original := instanceRuntimeRecord{Runtime: c}
			r := original
			empty := c
			empty.Translation = ""
			if err := b.publishTranslation(empty, c, false); err != nil {
				t.Fatal(err)
			}
			for _, join := range []bool{true, false, true, false} {
				before := r
				if err := r.setNetworkMembership(join); err != nil {
					t.Fatal(err)
				}
				if join && (r.Runtime.Translation != "" || r.SuspendedTranslation != c.Translation) || !join && r.Runtime != c {
					t.Fatal("lost standalone settings")
				}
				j := minecraftNetworkJournal{}
				a, _ := json.Marshal(before)
				z, _ := json.Marshal(r)
				j.Files = append(j.Files, minecraftNetworkFile{Path: filepath.Join(b.root, c.ID, "config.json"), Before: a, After: z, Existed: true})
				if join {
					j.After.Config.Enabled = true
					j.After.Config.Members = []string{c.ID}
				} else {
					j.Before.Config.Enabled = true
					j.After.Config.Members = []string{c.ID}
					j.Before.Config.Members = []string{c.ID}
				}
				if err := networkTranslationFiles(b, &j, before.Runtime, r.Runtime); err != nil || len(j.Files) != 4 {
					t.Fatal(err, len(j.Files))
				}
				for _, f := range j.Files[1:] {
					if !networkTranslationEvidence(b, j, c.ID, f) {
						t.Fatal("recovery rejected owned companion")
					}
					changed := f
					changed.After = []byte("foreign")
					if networkTranslationEvidence(b, j, c.ID, changed) {
						t.Fatal("accepted unowned companion")
					}
					if err := networkPublishFile(b, f.Path, f.After); err != nil {
						t.Fatal(err)
					}
					if err := b.publishTranslation(r.Runtime, before.Runtime, true); err != nil {
						t.Fatal(err)
					}
					if err := b.verifyTranslation(before); err != nil {
						t.Fatal(err)
					}
				}
				if err := b.publishTranslation(before.Runtime, r.Runtime, false); err != nil {
					t.Fatal(err)
				}
				for name := range translationUnits(c) {
					_, err := os.Stat(b.companionPath(name))
					if join != os.IsNotExist(err) {
						t.Fatal("unexpected gateway ownership", name, err)
					}
				}
			}
			ctx := context.WithValue(context.Background(), reviewedMigrationInstanceKey{}, reviewedMigrationInstance{id: c.ID, crossplayVerified: true})
			for _, mode := range []string{"", strings.Repeat("b", 64)} {
				next := original
				next.Runtime.Translation = mode
				r.EnvironmentSHA256 = strings.Repeat("c", 64)
				if err := b.selectTranslation(ctx, r, &next); err != nil || next.Runtime.Translation != mode {
					t.Fatal("destination overrode import", err)
				}
			}
		})
	}
}
