package reviewpkg

import (
	"os"
	"path/filepath"

	"github.com/TrebuchetDynamics/research-forge/internal/project"
)

func Archive(packagePath, archivePath string) error { return project.Archive(packagePath, archivePath) }

func Restore(archivePath, destination string) error { return project.Restore(archivePath, destination) }

// Inventory only files present in the transferred package after path validation.
func availableReplayInputs(root string, m Manifest) []string {
	inputs := []string{}
	for _, group := range [][]string{
		m.LockfileRefs, m.SourcePlanRefs, m.SourceRecordRefs, m.ImportReceiptRefs,
		{m.ExtractionSchemaRef, m.AcceptedEvidenceRef}, m.AnalysisArtifactRefs,
	} {
		for _, ref := range group {
			if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(ref))); err == nil && info.Mode().IsRegular() {
				inputs = append(inputs, ref)
			}
		}
	}
	return inputs
}
