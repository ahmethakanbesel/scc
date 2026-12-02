package httpx

// IdempotencyRecord is a request stored under its Idempotency-Key: the first response is replayed to a
// repeat with the same body (DECISIONS.md, 17).
type IdempotencyRecord struct {
	RequestHash string
	Status      int // 0 while the first request is still running
	Response    []byte
}
