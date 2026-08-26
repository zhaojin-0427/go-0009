package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// Event is one immutable link in the ordered recovery and audit chain.
type Event struct {
	Seq          int64           `json:"seq"`
	EventType    string          `json:"event_type"`
	EntityType   string          `json:"entity_type"`
	EntityID     string          `json:"entity_id"`
	Actor        string          `json:"actor"`
	PayloadJSON  json.RawMessage `json:"payload_json"`
	PreviousHash string          `json:"previous_hash"`
	EventHash    string          `json:"event_hash"`
	CreatedAt    time.Time       `json:"created_at"`
}

type hashEnvelope struct {
	Seq          int64           `json:"seq"`
	EventType    string          `json:"event_type"`
	EntityType   string          `json:"entity_type"`
	EntityID     string          `json:"entity_id"`
	Actor        string          `json:"actor"`
	PayloadJSON  json.RawMessage `json:"payload_json"`
	PreviousHash string          `json:"previous_hash"`
	CreatedAt    string          `json:"created_at"`
}

// Hash calculates the link hash from canonical payload and stable event metadata.
func Hash(event Event) (string, error) {
	payload, err := CanonicalJSON(event.PayloadJSON)
	if err != nil {
		return "", err
	}
	envelope := hashEnvelope{
		Seq: event.Seq, EventType: event.EventType, EntityType: event.EntityType,
		EntityID: event.EntityID, Actor: event.Actor, PayloadJSON: payload,
		PreviousHash: event.PreviousHash, CreatedAt: event.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return "", fmt.Errorf("encode audit hash envelope: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// Link fills the previous hash and current hash for the next sequence.
func Link(previous *Event, next Event) (Event, error) {
	if previous == nil {
		next.Seq = 1
		next.PreviousHash = ""
	} else {
		next.Seq = previous.Seq + 1
		next.PreviousHash = previous.EventHash
	}
	hash, err := Hash(next)
	if err != nil {
		return Event{}, err
	}
	next.EventHash = hash
	return next, nil
}
