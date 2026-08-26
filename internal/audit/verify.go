package audit

import "fmt"

// Verify validates continuity and hashes from the genesis event onward.
func Verify(events []Event) error {
	previousHash := ""
	for i, event := range events {
		expectedSeq := int64(i + 1)
		if event.Seq != expectedSeq {
			return fmt.Errorf("audit sequence: expected %d, got %d", expectedSeq, event.Seq)
		}
		if event.PreviousHash != previousHash {
			return fmt.Errorf("audit event %d: previous hash mismatch", event.Seq)
		}
		hash, err := Hash(event)
		if err != nil {
			return fmt.Errorf("audit event %d: %w", event.Seq, err)
		}
		if hash != event.EventHash {
			return fmt.Errorf("audit event %d: event hash mismatch", event.Seq)
		}
		previousHash = event.EventHash
	}
	return nil
}
