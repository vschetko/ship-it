package sim

import "math/rand/v2"

// Keyed streams (spec 0003 items 11–14, ADR 0001 amendment). Every stream is a PCG seeded
// from the game seed and a key, so an outcome depends only on its key: the commits a level
// produces don't depend on the pipeline, and a job attempt's rolls don't depend on any
// other commit, job or command. Changing a key or the range maths changes behaviour and
// needs an EngineVersion bump.

// keyCommits keys the stream of arrival gaps and bugs ("commits" in ASCII).
const keyCommits uint64 = 0x636f6d6d69747300

// jobKey keys one job attempt's stream: the top bit separates it from keyCommits, then the
// commit (31 bits), the block's index in the block order (8 bits) and the attempt (24 bits)
// each get their own field. maxRunMinutes keeps every value inside its field: a run has at
// most one commit and one attempt per job per game minute, far below 2^24.
func jobKey(commit CommitID, block BlockKind, attempt int) uint64 {
	return 1<<63 | uint64(commit)<<32 | uint64(blockIndex(block))<<24 | uint64(attempt)
}

// maxRunMinutes bounds a run so jobKey's fields can't overflow (10 ticks a minute, and
// every job attempt and commit gap lasts at least a minute).
const maxRunMinutes = 1 << 20

// stream wraps a PCG with our own range maths on its raw output (ADR 0001), so results
// don't depend on how math/rand/v2 implements IntN.
type stream struct{ src *rand.PCG }

func newStream(seed, key uint64) stream { return stream{src: rand.NewPCG(seed, key)} }

// intn returns a uniform integer in [0, n), n > 0, by rejection: values below 2^64 mod n
// are redrawn, so every result is equally likely.
func (s stream) intn(n uint64) uint64 {
	threshold := -n % n
	for {
		if x := s.src.Uint64(); x >= threshold {
			return x % n
		}
	}
}

// roll reports whether an event with the given rate in thousandths happens.
func (s stream) roll(rate int) bool { return int(s.intn(1000)) < rate }
