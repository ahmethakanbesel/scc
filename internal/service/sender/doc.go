// Package sender holds the sender use cases: dispatches (create, control, retry, callbacks), freezing
// and fan-out, the round-robin feeder, delivery and opt-outs. Each declares the storage and clients it
// needs as interfaces.
package sender
