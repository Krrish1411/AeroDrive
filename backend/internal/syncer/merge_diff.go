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

// Conflict describes a divergent edit to the exact same (table_name, row_id) on two devices.
type Conflict struct {
	ID         string     `json:"id"`
	Drive      string     `json:"drive"`
	RowID      string     `json:"row_id"`
	TableName  string     `json:"table_name,omitempty"`
	Local      DeltaEntry `json:"local"`
	Remote     DeltaEntry `json:"remote"`
	Resolution string     `json:"resolution,omitempty"`
}

func deltaCompositeKey(d DeltaEntry) string {
	return d.TableName + "\x00" + d.RowID
}

// compareDeltaLogicalOrder returns >0 when a is newer than b using the logical clock
// tuple (Rev, DeviceID, Seq), avoiding raw wall-clock skew across devices.
func compareDeltaLogicalOrder(a, b DeltaEntry) int {
	if a.Rev != b.Rev {
		if a.Rev > b.Rev {
			return 1
		}
		return -1
	}
	if a.DeviceID != b.DeviceID {
		if a.DeviceID > b.DeviceID {
			return 1
		}
		return -1
	}
	if a.Seq != b.Seq {
		if a.Seq > b.Seq {
			return 1
		}
		return -1
	}
	return 0
}

// ReconcileDeltas auto-merges changes to distinct (table_name, row_id) pairs and emits Conflicts
// ONLY when both local and remote modified the exact same row differently.
func ReconcileDeltas(drive string, local, remote []DeltaEntry) (autoMerged []DeltaEntry, conflicts []Conflict) {
	localByRow := make(map[string]DeltaEntry, len(local))
	for _, d := range local {
		k := deltaCompositeKey(d)
		if prev, ok := localByRow[k]; !ok || compareDeltaLogicalOrder(d, prev) >= 0 {
			localByRow[k] = d
		}
	}

	remoteByRow := make(map[string]DeltaEntry, len(remote))
	for _, d := range remote {
		k := deltaCompositeKey(d)
		if prev, ok := remoteByRow[k]; !ok || compareDeltaLogicalOrder(d, prev) >= 0 {
			remoteByRow[k] = d
		}
	}

	seen := make(map[string]struct{})
	for k, l := range localByRow {
		seen[k] = struct{}{}
		r, exists := remoteByRow[k]
		if !exists {
			autoMerged = append(autoMerged, l)
			continue
		}
		if l.Op == r.Op && l.PayloadJSON == r.PayloadJSON {
			autoMerged = append(autoMerged, l)
			continue
		}
		conflicts = append(conflicts, Conflict{
			ID:        uuid.NewString(),
			Drive:     drive,
			RowID:     l.RowID,
			TableName: l.TableName,
			Local:     l,
			Remote:    r,
		})
	}

	for k, r := range remoteByRow {
		if _, ok := seen[k]; !ok {
			autoMerged = append(autoMerged, r)
		}
	}

	sort.SliceStable(autoMerged, func(i, j int) bool {
		return compareDeltaLogicalOrder(autoMerged[i], autoMerged[j]) < 0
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
