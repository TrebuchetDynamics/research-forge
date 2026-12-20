package oss

import (
	"context"
	"testing"
)

type fakeForge struct{}

func (fakeForge) Fetch(_ context.Context, path string) (Repository, error) {
	return Repository{FullName: path}, nil
}

func (fakeForge) Search(context.Context, string, int) ([]Repository, error) {
	stars := 100
	return []Repository{{FullName: "team/first", URL: "https://forge.example/team/first"}, {FullName: "team/popular", Stars: &stars}, {FullName: "team/extra"}}, nil
}

func TestOSSSearchPreservesForgeRank(t *testing.T) {
	rows, err := SearchForge(context.Background(), fakeForge{}, "local", "review", 2)
	if err != nil || len(rows) != 2 || rows[0].Rank != 1 || rows[0].Stars != nil || rows[0].Host != "forge.example" || rows[1].Rank != 2 || rows[1].FullName != "team/popular" || rows[1].Source != "local" {
		t.Fatalf("%+v %v", rows, err)
	}
}
