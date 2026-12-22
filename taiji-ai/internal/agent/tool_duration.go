package agent

// toolShownDurationMs is the time shown on a tool row: the tool's own run
// plus its share of the model completion that wrote the call.
// The first call keeps any remainder so the shares add up to completionMs.
func toolShownDurationMs(execMs, completionMs int64, calls int, index int) int64 {
	if calls < 1 {
		calls = 1
	}
	if index < 0 || index >= calls {
		if execMs < 0 {
			return 0
		}
		return execMs
	}
	if completionMs < 0 {
		completionMs = 0
	}
	if execMs < 0 {
		execMs = 0
	}
	share := completionMs / int64(calls)
	if index == 0 {
		share += completionMs % int64(calls)
	}
	return execMs + share
}
