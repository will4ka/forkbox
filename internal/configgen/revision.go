package configgen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"

	"forklient/internal/profile"
)

// Revision returns the build revision of a profile: sha256 over the canonical
// profile, the sorted subscription bodies and the core name@version.
func Revision(p *profile.Profile, bodies map[string][]byte, coreName, coreVersion string) (string, error) {
	canon, err := profile.Canonical(p)
	if err != nil {
		return "", fmt.Errorf("configgen: revision: %w", err)
	}
	ids := make([]string, 0, len(bodies))
	for id := range bodies {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	h := sha256.New()
	h.Write(canon)
	h.Write([]byte("\n"))
	for _, id := range ids {
		body := bodies[id]
		fmt.Fprintf(h, "%s\n%d\n", id, len(body))
		h.Write(body)
		h.Write([]byte("\n"))
	}
	h.Write([]byte(coreName + "@" + coreVersion))
	return hex.EncodeToString(h.Sum(nil)), nil
}
