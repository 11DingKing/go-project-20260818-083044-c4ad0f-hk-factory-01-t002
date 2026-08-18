package idgen

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Generator creates unique identifiers.
type Generator struct {
	nodeID [6]byte
}

func New(nodeID string) *Generator {
	g := &Generator{}
	if len(nodeID) >= 6 {
		copy(g.nodeID[:], []byte(nodeID)[:6])
	} else {
		// derive a stable node id
		g.nodeID = [6]byte{0, 0, 0, 0, 0, 0}
		copy(g.nodeID[:], []byte(nodeID))
	}
	return g
}

// ULID-like: 32 hex chars encoding timestamp + random + node.
func (g *Generator) NewID(prefix string) string {
	ts := time.Now().UnixMilli()
	var rnd [10]byte
	_, _ = rand.Read(rnd[:])
	id := fmt.Sprintf("%s-%013x-%s", prefix, ts, hex.EncodeToString(rnd[:]))
	return id
}

// NewUUID returns a standard UUIDv4 string.
func (g *Generator) NewUUID() string {
	return uuid.NewString()
}

// NewSlipNumber generates a human-readable slip number.
func (g *Generator) NewSlipNumber(prefix string) string {
	ts := time.Now().Format("20060102-150405")
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	return fmt.Sprintf("%s-%s-%s", prefix, ts, hex.EncodeToString(rnd[:]))
}

// NewBillNumber generates a bill number for the given period.
func (g *Generator) NewBillNumber(period string, seq int) string {
	return fmt.Sprintf("BILL-%s-%04d", period, seq)
}

// NewReconNumber generates a reconciliation number.
func (g *Generator) NewReconNumber(period string, seq int) string {
	return fmt.Sprintf("RECON-%s-%04d", period, seq)
}
