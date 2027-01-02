package syncer

import (
	"fmt"
	"sort"

	"github.com/google/uuid"
)

const (
	ResolutionKeepLocal = "keep_local"
	ResolutionKeepCloud = "keep_cloud"
	ResolutionKeepBoth  = "keep_both"
)

// Conflict describes a divergent edit to the exact same node_id on two devices.
type Conflict struct {
	ID            string     `json:"id"`
	Drive         string     `json:"drive"`
	RowID         string     `json:"row_id"`
	Local         DeltaEntry `json:"local"`
	Remote        DeltaEntry `json:"remote"`
	Resolution    string     `json:"resolution,omitempty"`
}

// ReconcileDeltas auto-merges changes to distinct row_ids and emits Conflicts
// ONLY when both local and remote modified the exact same row_id differently.
func ReconcileDeltas(drive string, local, remote []DeltaEntry) (autoMerged []DeltaEntry, conflicts []Conflict) {
	localByRow := make(map[string]DeltaEntry, len(local))
	for _, d := range local {
		if prev, ok := localByRow[d.RowID]; !ok || d.CreatedAt > prev.CreatedAt || (d.CreatedAt == prev.CreatedAt && d.Seq >= prev.Seq) {
			localByRow[d.RowID] = d
		}
	}

	remoteByRow := make(map[string]DeltaEntry, len(remote))
	for _, d := range remote {
		if prev, ok := remoteByRow[d.RowID]; !ok || d.CreatedAt > prev.CreatedAt || (d.CreatedAt == prev.CreatedAt && d.Seq >= prev.Seq) {
			remoteByRow[d.RowID] = d
		}
	}

	seen := make(map[string]struct{})
	for rowID, l := range localByRow {
		seen[rowID] = struct{}{}
		r, exists := remoteByRow[rowID]
		if !exists {
			autoMerged = append(autoMerged, l)
			continue
		}
		if l.Op == r.Op && l.PayloadJSON == r.PayloadJSON {
			autoMerged = append(autoMerged, l)
			continue
		}
		conflicts = append(conflicts, Conflict{
			ID:     uuid.NewString(),
			Drive:  drive,
			RowID:  rowID,
			Local:  l,
			Remote: r,
		})
	}

	for rowID, r := range remoteByRow {
		if _, ok := seen[rowID]; !ok {
			autoMerged = append(autoMerged, r)
		}
	}

	sort.SliceStable(autoMerged, func(i, j int) bool {
		if autoMerged[i].CreatedAt != autoMerged[j].CreatedAt {
			return autoMerged[i].CreatedAt < autoMerged[j].CreatedAt
		}
		return autoMerged[i].Seq < autoMerged[j].Seq
	})
	return autoMerged, conflicts
}

// ValidateResolution ensures choice is keep_local, keep_cloud, or keep_both.
func ValidateResolution(choice string) error {
	switch choice {
	case ResolutionKeepLocal, ResolutionKeepCloud, ResolutionKeepBoth:
		return nil
	default:
		return fmt.Errorf("syncer.resolve: invalid choice %q", choice)
	}
}
