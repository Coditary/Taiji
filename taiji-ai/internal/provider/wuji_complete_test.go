package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"google.golang.org/grpc"

	wujiv1 "github.com/coditary/wuji-core/api/proto/v1"
	wujidriver "github.com/coditary/wuji-core/pkg/driver"
)

type stubWujiCoreClient struct {
	callResp *wujiv1.CallResponse
	callErr  error
	errs     []error
	last     *wujiv1.CallRequest
}

func (s *stubWujiCoreClient) Call(ctx context.Context, in *wujiv1.CallRequest, opts ...grpc.CallOption) (*wujiv1.CallResponse, error) {
	s.last = in
	if len(s.errs) > 0 {
		err := s.errs[0]
		s.errs = s.errs[1:]
		if err != nil {
			return nil, err
		}
	}
	return s.callResp, s.callErr
}

func (s *stubWujiCoreClient) GenerateTextStream(ctx context.Context, in *wujiv1.CallRequest, opts ...grpc.CallOption) (grpc.ServerStreamingClient[wujiv1.TextStreamChunk], error) {
	return nil, fmt.Errorf("stream not used in test")
}

func (s *stubWujiCoreClient) Ping(ctx context.Context, in *wujiv1.PingRequest, opts ...grpc.CallOption) (*wujiv1.PingResponse, error) {
	return &wujiv1.PingResponse{}, nil
}

func (s *stubWujiCoreClient) PutFiles(ctx context.Context, in *wujiv1.PutFilesRequest, opts ...grpc.CallOption) (*wujiv1.PutFilesResponse, error) {
	return nil, fmt.Errorf("not implemented")
}

func (s *stubWujiCoreClient) GetFiles(ctx context.Context, in *wujiv1.GetFilesRequest, opts ...grpc.CallOption) (*wujiv1.GetFilesResponse, error) {
	return nil, fmt.Errorf("not implemented")
}

func TestWujiProviderComplete(t *testing.T) {
	payload, _ := json.Marshal(map[string]any{
		"text":          "hello wuji",
		"tokens_used":   4,
		"input_tokens":  2,
		"finish_reason": "stop",
		"thinking":      "hmm",
	})
	p := &wujiProvider{
		id:          "wuji-test",
		driverID:    "dummy",
		model:       "test-model",
		maxTokens:   128,
		temperature: 0.2,
		client: &WujiCoreClient{
			client: &stubWujiCoreClient{
				callResp: &wujiv1.CallResponse{PayloadJson: payload},
			},
		},
	}
	resp, err := p.Complete(context.Background(), CompletionRequest{
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "hello wuji" || resp.FinishReason != "stop" {
		t.Fatalf("resp=%+v", resp)
	}
	if len(resp.ThinkingBlocks) != 1 || resp.ThinkingBlocks[0].Text != "hmm" {
		t.Fatalf("thinking=%+v", resp.ThinkingBlocks)
	}
	if p.ID() != "wuji-test" || p.Type() != "wuji" {
		t.Fatalf("id/type mismatch")
	}
}

func TestWujiProviderForwardsSamplingAndLoRA(t *testing.T) {
	seed := 7
	stub := &stubWujiCoreClient{callResp: &wujiv1.CallResponse{PayloadJson: []byte(`{"text":"ok","finish_reason":"stop"}`)}}
	p := &wujiProvider{
		id:       "llama",
		driverID: "llama",
		model:    "gemma4:e2b",
		client:   &WujiCoreClient{client: stub},
	}
	_, err := p.Complete(context.Background(), CompletionRequest{
		Messages:          []Message{{Role: RoleUser, Content: "hi"}},
		Temperature:       0,
		TopP:              0.9,
		TopK:              40,
		MinP:              0.05,
		FrequencyPenalty:  0.2,
		PresencePenalty:   -0.1,
		RepetitionPenalty: 1.1,
		Stop:              []string{"END"},
		Seed:              &seed,
		LoRAs:             []LoRARef{{Path: "/models/style.gguf", Weight: 0.5}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Request wujidriver.TextRequest `json:"request"`
	}
	if err := json.Unmarshal(stub.last.GetPayloadJson(), &payload); err != nil {
		t.Fatal(err)
	}
	req := payload.Request
	if req.Temperature != 0.7 {
		t.Fatalf("temperature = %v", req.Temperature)
	}
	if req.TopP != 0.9 || req.TopK != 40 || req.MinP != 0.05 {
		t.Fatalf("sampling = %+v", req)
	}
	if req.FrequencyPenalty != 0.2 || req.PresencePenalty != -0.1 || req.RepetitionPenalty != 1.1 {
		t.Fatalf("penalties = %+v", req)
	}
	if len(req.StopSequences) != 1 || req.StopSequences[0] != "END" {
		t.Fatalf("stop = %#v", req.StopSequences)
	}
	if req.Seed == nil || *req.Seed != 7 {
		t.Fatalf("seed = %#v", req.Seed)
	}
	if len(req.LoRAs) != 1 || req.LoRAs[0].Path != "/models/style.gguf" || req.LoRAs[0].Weight != 0.5 {
		t.Fatalf("loras = %#v", req.LoRAs)
	}
}

func TestWujiProviderKeepsExplicitTemperature(t *testing.T) {
	stub := &stubWujiCoreClient{callResp: &wujiv1.CallResponse{PayloadJson: []byte(`{"text":"ok"}`)}}
	p := &wujiProvider{
		driverID:    "llama",
		temperature: 0.2,
		client:      &WujiCoreClient{client: stub},
	}
	if _, err := p.Complete(context.Background(), CompletionRequest{
		Messages:    []Message{{Role: RoleUser, Content: "hi"}},
		Temperature: 0.15,
	}); err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Request struct {
			Temperature float64 `json:"temperature"`
		} `json:"request"`
	}
	if err := json.Unmarshal(stub.last.GetPayloadJson(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Request.Temperature != 0.15 {
		t.Fatalf("temperature = %v", payload.Request.Temperature)
	}
}

func TestWujiProviderRetriesTransientThenSucceeds(t *testing.T) {
	stub := &stubWujiCoreClient{
		callResp: &wujiv1.CallResponse{PayloadJson: []byte(`{"text":"recovered","finish_reason":"stop"}`)},
		errs: []error{
			errors.New("EOF"),
			errors.New("connection reset by peer"),
		},
	}
	var restarts int
	p := &wujiProvider{
		driverID: "llama",
		client:   &WujiCoreClient{client: stub},
		after: func(time.Duration) <-chan time.Time {
			ch := make(chan time.Time, 1)
			ch <- time.Now()
			return ch
		},
		restartCore: func(context.Context) error {
			restarts++
			return nil
		},
	}
	p.dial = func(context.Context) (*WujiCoreClient, error) {
		return &WujiCoreClient{client: stub}, nil
	}
	resp, err := p.Complete(context.Background(), CompletionRequest{
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "recovered" {
		t.Fatalf("content=%q", resp.Content)
	}
	if restarts != 1 {
		t.Fatalf("restarts=%d, want 1 (core stays up on the first blip)", restarts)
	}
}

func TestWujiProviderDoesNotRetryPermanent(t *testing.T) {
	stub := &stubWujiCoreClient{callErr: errors.New("invalid model")}
	var restarts int
	p := &wujiProvider{
		driverID: "llama",
		client:   &WujiCoreClient{client: stub},
		restartCore: func(context.Context) error {
			restarts++
			return nil
		},
	}
	_, err := p.Complete(context.Background(), CompletionRequest{
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
	})
	if err == nil || err.Error() != "invalid model" {
		t.Fatalf("err=%v", err)
	}
	if restarts != 0 {
		t.Fatalf("restarts=%d", restarts)
	}
}

func TestWujiHelpersFirstNonEmpty(t *testing.T) {
	if got := firstPositive(0, 9); got != 9 {
		t.Fatalf("firstPositive=%d", got)
	}
	if got := firstPositiveFloat(0, 0.5); got != 0.5 {
		t.Fatalf("firstPositiveFloat=%v", got)
	}
	if got := firstNonEmpty("", "x", "y"); got != "x" {
		t.Fatalf("firstNonEmpty=%q", got)
	}
}
