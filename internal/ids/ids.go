package ids

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

func New(prefix string) string {
	entropy := ulid.Monotonic(rand.Reader, 0)
	id := ulid.MustNew(ulid.Timestamp(time.Now().UTC()), entropy)
	return prefix + "_" + strings.ToLower(id.String())
}

func ChildID(parentEventID string, mappingVersion int, index int) string {
	var buf [8]byte
	binary.BigEndian.PutUint32(buf[0:4], uint32(mappingVersion))
	binary.BigEndian.PutUint32(buf[4:8], uint32(index))
	return fmt.Sprintf("%s_c%d_%d", parentEventID, mappingVersion, index)
}

func ProcessingID(childID string, configVersion int) string {
	return fmt.Sprintf("%s_v%d", childID, configVersion)
}
