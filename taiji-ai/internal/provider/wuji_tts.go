package provider

import (
	"context"
	"encoding/json"

	wujidriver "github.com/coditary/wuji-core/pkg/driver"
)

// GenerateAudio runs an audio request (including text-to-speech) through Wuji core.
func (c *WujiCoreClient) GenerateAudio(ctx context.Context, driverID string, req wujidriver.AudioRequest) (*wujidriver.AudioResponse, error) {
	raw, err := c.call(ctx, "GenerateAudio", map[string]any{
		"driver_id": driverID,
		"request":   req,
	})
	if err != nil {
		return nil, err
	}
	var out wujidriver.AudioResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
