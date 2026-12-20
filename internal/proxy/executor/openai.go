package executor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"9router/proxy/internal/log"
	"9router/proxy/internal/proxy"
	"9router/proxy/internal/proxy/paramfix"
	"9router/proxy/internal/shutdown"
	"9router/proxy/internal/translator"
)

// paramfixProvider resolves the provider id a rule should be scoped to. The
// dispatch site sets it from the same value used to look the executor up, which
// is what the rule table is keyed on.
func paramfixProvider(req *Request) string { return req.Provider }

// paramfixModel resolves the model id, preferring the explicitly extracted name
// and falling back to the body so a rule cannot be skipped because the caller
// left ModelName empty.
func paramfixModel(req *Request) string {
	if req.ModelName != "" {
		return req.ModelName
	}
	var probe struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(req.Body, &probe)
	return probe.Model
}

// injectStreamUsage adds stream_options.include_usage to an OpenAI chat body
// that streams, so the upstream emits a final usage object.
//
// OpenAI (and every gateway that copies its defaults) sends no usage at all on
// a streamed turn unless the caller asks, which is why usageHistory recorded
// cached_tokens=0 for cache hits and estimated the prompt from character count.
// Skipped when the body is not OpenAI chat (no messages), when the upstream
// speaks Claude Messages (a field it would reject), or when the caller already
// chose an option — a caller that sets include_usage=false gets what it asked.
func injectStreamUsage(body []byte, upstreamClaude bool) ([]byte, bool) {
	if len(body) == 0 || upstreamClaude {
		return body, false
	}
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return body, false
	}
	if stream, ok := m["stream"].(bool); !ok || !stream {
		return body, false
	}
	if _, ok := m["messages"]; !ok {
		return body, false
	}
	if _, ok := m["stream_options"]; ok {
		return body, false
	}
	m["stream_options"] = map[string]any{"include_usage": true}
	out, err := json.Marshal(m)
	if err != nil {
		return body, false
	}
	return out, true
}

// ForwardOpenAI sends an OpenAI-format request and writes the response.
func ForwardOpenAI(w http.ResponseWriter, req *Request) error {
	// A streamed OpenAI turn carries no usage object unless the caller asks for
	// one, and the OpenAI default is "do not ask". Every cache hit therefore
	// logged cached_tokens=0 and the prompt count fell back to a character
	// estimate, because the number never arrived. Asking here costs one field
	// and paramfix drops it again if a strict gateway refuses it, so a provider
	// that does not know the extension still serves the request.
	var usageInjected bool
	req.Body, usageInjected = injectStreamUsage(req.Body, req.UpstreamClaude)

	// Single choke point for parameter corrections, matching 9Router's
	// executors/default.js transformRequest. Every OpenAI-compatible provider
	// passes through here, so a rule added to paramfix.Rules applies everywhere
	// instead of having to be repeated per executor.
	req.Body = paramfix.Apply(paramfixProvider(req), paramfixModel(req), req.Body)

	// A strict OpenAI-compatible gateway rejects the whole request over a single
	// parameter it does not know, and the field is almost always one a client SDK
	// added by default rather than something the caller asked for. The rule table
	// above cannot cover these endpoints: their provider id is a generated UUID,
	// so there is no name to write a rule against. Repairing the response instead
	// of predicting it covers every compatible node, including ones added later.
	result := forwardWithParamRepair(req)
	// A gateway that refuses the extension without naming it would otherwise
	// fail the whole turn; stream_options is optional by definition, so a 400
	// we could not attribute gets exactly one retry without it.
	if result.err != nil && usageInjected {
		var ue *proxy.UpstreamError
		if errors.As(result.err, &ue) && ue.StatusCode == http.StatusBadRequest {
			if dropped, changed := paramfix.DropFields(req.Body, "stream_options"); changed {
				req.Body = dropped
				result = forwardWithParamRepair(req)
			}
		}
	}
	if result.err != nil {
		return fmt.Errorf("ForwardOpenAI upstream: %w", result.err)
	}
	resp := result.resp

	var bodyCloser io.Closer = resp.Body
	defer func() {
		if bodyCloser != nil {
			bodyCloser.Close()
		}
	}()

	if req.IsStream {
		stallReader := proxy.NewStallReaderWithContext(req.Ctx, resp.Body, 0, "openai")
		bodyCloser = stallReader
		if req.UpstreamClaude {
			// Upstream is Claude Messages, client is OpenAI (/v1/chat/completions):
			// translate the response instead of passing Claude SSE through.
			return handleClaudeMessagesStream(w, req, stallReader)
		}
		return execSSEStream(w, stallReader, req)
	}
	if req.UpstreamClaude {
		return handleClaudeMessagesNonStream(w, req, resp.Body)
	}
	if req.ToolNameMap != nil {
		// Claude OAuth tool cloaking: restore original tool names before
		// the response reaches the client.
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
		if rerr != nil {
			return fmt.Errorf("read upstream body: %w", rerr)
		}
		decloaked := DecloakClaudeResponseBody(raw, req.ToolNameMap)
		return jsonResponse(req.Ctx, w, bytes.NewReader(decloaked), req.TranslateResp, req.ResponseBuf)
	}
	return jsonResponse(req.Ctx, w, resp.Body, req.TranslateResp, req.ResponseBuf)
}

func execSSEStream(w http.ResponseWriter, upstream io.Reader, req *Request) error {
	startTime := req.StartTime
	if startTime.IsZero() {
		startTime = time.Now()
	}
	return sseStream(w, upstream, req.TranslateResp, startTime, req.TTFT, req.ResponseBuf, req.Ctx, req.ToolNameMap)
}

// peekBareForExecutor is the executor-facing twin of the chat-layer peek.
// It reads the first upstream bytes (before SSE headers are committed) and
// promotes a 200 whose body is one bare error object (OpenCode's
// FreeUsageLimitError, not `data:`-framed) to an upstream error so the
// fallback loop sees the throttle instead of the client hanging on a
// finish_reason-less stream. Returns the replaceable reader when it is not
// an error, so callers can lose nothing.
func peekBareForExecutor(body io.Reader) (error, io.Reader) {
	buffered := bufio.NewReader(body)
	raw, err := buffered.Peek(2048)
	if err != nil {
		if short, serr := buffered.Peek(64); serr == nil {
			raw = short
		} else {
			return nil, &peekedReadCloser{Reader: buffered}
		}
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, &peekedReadCloser{Reader: buffered}
	}
	if bytes.HasPrefix(trimmed, []byte("data:")) {
		return nil, &peekedReadCloser{Reader: buffered}
	}
	// free-pi's ad gate is served as a plain JSON completion object — not an SSE
	// frame — even when the caller asked for stream=true. A streamed request
	// would therefore commit SSE headers and then hand the client the gate's
	// instruction as if the model had said it. Recognised here, before anything
	// is written, so it fails as an upstream error instead.
	//
	// freePiAdGateBody requires both the gate's opening phrase AND an all-zero
	// usage block, so a real completion that merely mentions free-pi's ads (and
	// is billed for its tokens) is never mistaken for the gate.
	if bytes.Contains(trimmed, []byte(`"usage"`)) {
		full, _ := io.ReadAll(buffered)
		if gate := freePiAdGateBody(full); gate != "" {
			return freePiAdGateError(gate), nil
		}
		return nil, &peekedReadCloser{Reader: bytes.NewReader(full)}
	}
	if !bytes.Contains(trimmed, []byte(`"type":"error"`)) {
		return nil, &peekedReadCloser{Reader: buffered}
	}
	full, _ := io.ReadAll(buffered)
	if err := proxy.ParseBareErrorBody(full); err != nil {
		return err, nil
	}
	return nil, &peekedReadCloser{Reader: bytes.NewReader(full)}
}

func peekedReaderRead(b []byte) { _ = b }

// sseStream pipes SSE chunks to client with optional format translation.
func sseStream(w http.ResponseWriter, upstream io.Reader, translate bool, startTime time.Time, ttft *int64, buf io.Writer, ctx context.Context, toolNameMap map[string]string) error {
	hw := proxy.NewHeartbeatWriter(ctx, w, 0)
	defer hw.Close()

	// Peek the first upstream bytes *before* SSE headers are written. A 200
	// whose body is one bare error object (OpenCode's FreeUsageLimitError)
	// is not a stream at all: committing the headers first would leave the
	// client on a finish_reason-less stream and the fallback loop would
	// never see the throttle. Return the error uncommitted instead.
	if ue, buffered := peekBareForExecutor(upstream); ue != nil {
		return ue
	} else if buffered != nil {
		upstream = buffered
	}

	flusher := proxy.FlushAndWrite(hw)

	if !translate {
		if toolNameMap != nil {
			decloaker := NewClaudeStreamDecloaker(toolNameMap)
			var writeErr error
			doneSent := false
			sawTerminal := false // saw message_delta (with stop_reason) or message_stop
			err := proxy.ScanStream(upstream, func(chunk []byte) {
				if writeErr != nil || doneSent {
					return
				}
				events := decloaker.Events(chunk)
				for _, ev := range events {
					if len(ev.Payload) == 0 {
						continue
					}
					if bytes.Contains(ev.Payload, []byte(`"message_delta"`)) || bytes.Contains(ev.Payload, []byte(`"message_stop"`)) {
						sawTerminal = true
					}
					if bytes.Equal(bytes.TrimSpace(ev.Payload), []byte("[DONE]")) {
						line := fmt.Appendf(nil, "data: [DONE]\n\n")
						if _, werr := hw.Write(line); werr != nil {
							writeErr = werr
						}
						if flusher != nil {
							flusher.Flush()
						}
						doneSent = true
						return
					}
					if ttft != nil && *ttft == 0 {
						*ttft = time.Since(startTime).Milliseconds()
					}
					if buf != nil {
						buf.Write(ev.Payload)
					}
					var line []byte
					if ev.Type != "" {
						line = fmt.Appendf(nil, "event: %s\ndata: %s\n\n", ev.Type, string(ev.Payload))
					} else {
						line = fmt.Appendf(nil, "data: %s\n\n", string(ev.Payload))
					}
					if _, werr := hw.Write(line); werr != nil {
						// Client went away mid-stream: stop feeding it and report
						// the abort instead of recording a 200.
						writeErr = werr
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
				}
			})
			if writeErr != nil {
				return fmt.Errorf("write to client: %w", writeErr)
			}
			// Truncated or mid-stream aborted upstream: synthesize a terminal
			// error event (mirrors SSECopy's finish_reason synthesis, PR #4079)
			// so native clients do not hang on a stream with no end.
			if err != nil || !sawTerminal {
				term := "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"api_error\",\"message\":\"upstream stream ended before completion\"}}\n\n"
				_, _ = hw.Write([]byte(term))
				if flusher != nil {
					flusher.Flush()
				}
			}
			return err
		}
		var capturedUsage *translator.OpenAIUsage
		var sseLineBuf bytes.Buffer
		parseSSEUsageLine := func(line []byte) {
			trimmed := bytes.TrimSpace(line)
			if !bytes.HasPrefix(trimmed, []byte("data:")) {
				return
			}
			payload := bytes.TrimSpace(trimmed[5:])
			if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) || !bytes.Contains(payload, []byte(`"usage"`)) {
				return
			}
			if u := translator.ParseResponseUsage(payload); u != nil && (u.PromptTokens > 0 || u.CompletionTokens > 0 || u.GetCachedTokens() > 0) {
				if capturedUsage == nil {
					capturedUsage = &translator.OpenAIUsage{}
				}
				if u.PromptTokens > 0 {
					capturedUsage.PromptTokens = u.PromptTokens
				}
				if u.CompletionTokens > 0 {
					capturedUsage.CompletionTokens = u.CompletionTokens
				}
				if cached := u.GetCachedTokens(); cached > 0 {
					capturedUsage.CachedTokens = cached
				}
				if u.CacheCreationInputTokens > 0 {
					capturedUsage.CacheCreationInputTokens = u.CacheCreationInputTokens
				}
				if u.CompletionTokensDetails != nil {
					capturedUsage.CompletionTokensDetails = u.CompletionTokensDetails
				}
			}
		}
		copyErr := proxy.SSECopy(hw, upstream, flusher, func(chunk []byte) {
			if ttft != nil && *ttft == 0 {
				*ttft = time.Since(startTime).Milliseconds()
			}
			if buf != nil {
				buf.Write(chunk)
			}
			// Buffer partial SSE lines across 4KB TCP read boundaries so a usage
			// frame split across two chunks is still parsed completely.
			sseLineBuf.Write(chunk)
			for {
				b := sseLineBuf.Bytes()
				idx := bytes.IndexByte(b, '\n')
				if idx < 0 {
					// Cap retained partial line memory (usage lines are small).
					if sseLineBuf.Len() > 256<<10 {
						sseLineBuf.Reset()
					}
					break
				}
				parseSSEUsageLine(b[:idx])
				sseLineBuf.Next(idx + 1)
			}
		})
		if sseLineBuf.Len() > 0 {
			parseSSEUsageLine(sseLineBuf.Bytes())
		}
		if capturedUsage != nil {
			translator.SetUsage(ctx, capturedUsage)
		}
		return copyErr
	}

	sessionKey := fmt.Sprintf("stream-%d", time.Now().UnixNano())
	defer translator.ClearStreamState(sessionKey)
	finished := false
	err := proxy.ScanStream(upstream, func(chunk []byte) {
		translated, err := translator.TranslateOpenAIToClaudeStreamSession(sessionKey, chunk)
		if err != nil {
			log.Error("executor", "translate error", "error", err)
			return
		}
		if translated == nil {
			return
		}
		if bytes.Contains(translated, []byte("[DONE]")) {
			finished = true
		}
		if ttft != nil && *ttft == 0 {
			*ttft = time.Since(startTime).Milliseconds()
		}
		if buf != nil {
			buf.Write(translated)
		}
		hw.Write(translated)
		if flusher != nil {
			flusher.Flush()
		}
	})
	// Same shutdown terminator as the chat path: end with [DONE] on abort.
	if shutdown.Fired() && !finished {
		hw.Write([]byte("data: [DONE]\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
	}
	// Pull actual accumulated usage (incl. cached tokens) out of the session so
	// the log sees real numbers instead of the fallback estimate.
	if usage := translator.GetStreamUsage(sessionKey); usage != nil {
		translator.SetUsage(ctx, usage)
	}
	return err
}

// jsonResponse writes the upstream JSON response with optional translation.
func jsonResponse(ctx context.Context, w http.ResponseWriter, upstream io.Reader, translate bool, buf io.Writer) error {
	body, err := io.ReadAll(io.LimitReader(upstream, 10*1024*1024))
	if err != nil {
		return fmt.Errorf("read upstream response: %w", err)
	}
	return jsonResponseBody(ctx, w, body, translate, buf)
}

// jsonResponseBody is jsonResponse for callers that already hold the bytes.
//
// It exists so a provider whose upstream signals a refusal INSIDE a 200 body
// can inspect it before it is written: free-pi's ad gate answers 200 with the
// gate instruction as the assistant message and zero usage, and handing that to
// the client unchanged makes an instruction look like a model answer.
func jsonResponseBody(ctx context.Context, w http.ResponseWriter, body []byte, translate bool, buf io.Writer) error {

	body = translator.UnwrapClineEnvelope(body)

	if buf != nil {
		buf.Write(body)
	}

	if translate {
		translated, usage, err := translator.TranslateOpenAIToClaude(body)
		if err == nil && usage != nil {
			if ctx != nil {
				translator.SetUsage(ctx, usage)
			} else {
				translator.SetLastUsage(usage)
			}
		}
		if err != nil || translated == nil {
			log.Error("executor", "json translate error", "error", err)
			// Fall back to original response
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write(body)
			return nil
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(translated)
		return nil
	}

	if usage := translator.ParseResponseUsage(body); usage != nil {
		if ctx != nil {
			translator.SetUsage(ctx, usage)
		} else {
			translator.SetLastUsage(usage)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(body)
	return nil
}
