package business //nolint:testpackage // tests the unexported document bag merge

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/chatagent/service/engine"
)

func TestMergeDocs_ReplacesSameDocumentAndBoundsTheBag(t *testing.T) {
	stored := []engine.Document{
		{Name: "capabilities", Kind: "cv", Text: "old cv"},
		{Name: "opportunity", Kind: "listing", Text: "job 1"},
	}
	got := mergeDocs(stored, []engine.Document{
		{Name: "opportunity", Kind: "listing", Text: "job 2"},
		{Name: "opportunity", Kind: "listing", Text: "job 3"},
	})
	require.Equal(t, []engine.Document{
		{Name: "capabilities", Kind: "cv", Text: "old cv"},
		{Name: "opportunity", Kind: "listing", Text: "job 3"},
	}, got, "re-sending a document replaces it")

	var many []engine.Document
	for i := range 20 {
		many = append(many, engine.Document{Name: fmt.Sprintf("doc%d", i), Kind: "note", Text: "x"})
	}
	got = mergeDocs(nil, many)
	require.Len(t, got, maxStoredDocs)
	require.Equal(t, "doc19", got[len(got)-1].Name)
}

func TestMergeDocs_NeverEvictsTheCV(t *testing.T) {
	stored := []engine.Document{{Name: "capabilities", Kind: "cv", Text: "cv"}}
	var notes []engine.Document
	for i := range 20 {
		notes = append(notes, engine.Document{Name: fmt.Sprintf("n%d", i), Kind: "note", Text: "x"})
	}
	got := mergeDocs(stored, notes)
	require.Len(t, got, maxStoredDocs)
	require.Equal(t, "cv", got[0].Kind, "the CV survives the cap")
	require.Equal(t, "n19", got[len(got)-1].Name)
}
