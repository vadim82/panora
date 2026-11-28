package playback

import (
	"slices"

	"github.com/vadim82/panora/internal/catalog"
)

func newCandidateDraw(mode string, pools []providerPool, draw func(int) int, round *candidateRound) func() (catalog.Candidate, bool) {
	if mode == rotationShuffleAllImages {
		return shuffleDraw(pools, draw, round)
	}
	return func() (catalog.Candidate, bool) {
		return drawCandidate(pools, round, draw)
	}
}

type shuffleIdentity struct {
	imageID int64
	hash    string
}

func shuffleDraw(pools []providerPool, draw func(int) int, round *candidateRound) func() (catalog.Candidate, bool) {
	// Catalog IDs are shared across search memberships. A known content hash
	// also joins aliases with different IDs, including copies across providers.
	indices := make(map[shuffleIdentity]int)
	var available [][]catalog.Candidate
	for _, provider := range pools {
		for _, input := range provider.inputs {
			for _, candidate := range input {
				key := shuffleIdentity{hash: candidate.Hash}
				if key.hash == "" {
					key.imageID = candidate.Identity.ImageID
				}
				index, exists := indices[key]
				if !exists {
					index = len(available)
					indices[key] = index
					available = append(available, nil)
				}
				available[index] = append(available[index], candidate)
			}
		}
	}
	var retry [][]catalog.Candidate
	var eligible []int
	untriedProvider := func(candidate catalog.Candidate) bool {
		return !round.blocked[candidate.Identity.ProviderID] && !queuedCandidate(candidate, round.queued)
	}
	return func() (catalog.Candidate, bool) {
		// A new slot gives every remaining distinct image an equal chance,
		// including images with a failed membership in the previous slot.
		if len(round.blocked) == 0 && len(retry) > 0 {
			available = append(available, retry...)
			retry = nil
		}
		for {
			if len(available) == 0 {
				available, retry = retry, available
			}
			if len(available) == 0 {
				return catalog.Candidate{}, false
			}
			// The first draw includes every distinct image. After a failed
			// attempt, give other providers a turn before retrying that provider.
			eligible = eligible[:0]
			if len(round.blocked) != 0 {
				for i, memberships := range available {
					if slices.ContainsFunc(memberships, untriedProvider) {
						eligible = append(eligible, i)
					}
				}
			}
			var index int
			if len(eligible) == 0 {
				clear(round.blocked)
				index = draw(len(available))
			} else {
				index = eligible[draw(len(eligible))]
			}
			memberships := available[index]
			last := len(available) - 1
			available[index] = available[last]
			available[last] = nil
			available = available[:last]

			// Give other images a turn before trying another membership of a
			// failed image. Each membership retains its own source rules.
			eligible = eligible[:0]
			for i, candidate := range memberships {
				if untriedProvider(candidate) {
					eligible = append(eligible, i)
				}
			}
			if len(eligible) == 0 { // All memberships in this group are already queued.
				continue
			}
			member := eligible[0]
			if len(eligible) > 1 {
				member = eligible[draw(len(eligible))]
			}
			picked := memberships[member]

			last = len(memberships) - 1
			memberships[member] = memberships[last]
			if last > 0 {
				retry = append(retry, memberships[:last])
			}
			round.blocked[picked.Identity.ProviderID] = true
			return picked, true
		}
	}
}
