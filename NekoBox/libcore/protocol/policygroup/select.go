package policygroup

import "math/rand"

func pickLocked(mode string, tags []string, states map[string]*nodeState, current string, tolerance uint16, rng *rand.Rand) string {
	if len(tags) == 0 {
		return ""
	}
	healthy := healthyTags(tags, states)
	if len(healthy) == 0 {
		if current != "" {
			return current
		}
		return tags[0]
	}
	switch mode {
	case TypeFallback:
		for _, tag := range tags {
			state := states[tag]
			if state != nil && state.checked && state.ok {
				return tag
			}
		}
		return healthy[0]
	case TypeRandom:
		if currentHealthy(current, states) {
			return current
		}
		if rng == nil {
			return healthy[0]
		}
		return healthy[rng.Intn(len(healthy))]
	case TypeStable:
		return pickStable(healthy, states, current)
	case TypeLoadBalance:
		if currentHealthy(current, states) {
			return current
		}
		return healthy[0]
	default:
		return pickLowestDelay(healthy, states, current, tolerance)
	}
}

func currentHealthy(tag string, states map[string]*nodeState) bool {
	state := states[tag]
	return tag != "" && state != nil && state.checked && state.ok
}

func pickLowestDelay(healthy []string, states map[string]*nodeState, current string, tolerance uint16) string {
	best := healthy[0]
	bestDelay := states[best].delay
	for _, tag := range healthy[1:] {
		delay := states[tag].delay
		if delay < bestDelay {
			best = tag
			bestDelay = delay
		}
	}
	if currentHealthy(current, states) {
		currentDelay := states[current].delay
		if uint32(currentDelay) <= uint32(bestDelay)+uint32(tolerance) {
			return current
		}
	}
	return best
}

func pickStable(healthy []string, states map[string]*nodeState, current string) string {
	best := healthy[0]
	bestScore := stableScore(states[best])
	for _, tag := range healthy[1:] {
		score := stableScore(states[tag])
		if score > bestScore {
			best = tag
			bestScore = score
		}
	}
	if currentHealthy(current, states) && stableScore(states[current])+50 >= bestScore {
		return current
	}
	return best
}

func stableScore(state *nodeState) int {
	if state == nil || len(state.history) == 0 {
		return -1
	}
	success := 0
	var delays []int
	for _, item := range state.history {
		if item.ok {
			success++
			delays = append(delays, int(item.delay))
		}
	}
	successRate := success * 1000 / len(state.history)
	if len(delays) == 0 {
		return successRate
	}
	sum := 0
	for _, delay := range delays {
		sum += delay
	}
	avg := sum / len(delays)
	jitter := 0
	for _, delay := range delays {
		diff := delay - avg
		if diff < 0 {
			diff = -diff
		}
		jitter += diff
	}
	jitter /= len(delays)
	return successRate*10 - avg - jitter*2
}
