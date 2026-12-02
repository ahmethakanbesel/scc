// Package sender is the domain of the sender service: dispatches (a launched campaign as the sender
// sees it), messages and their statuses, delivery outcomes, the jobs that move them and the live
// numbers (DECISIONS.md, 12, 15, 36, 41 and 42). It is pure: no storage, no HTTP.
package sender
