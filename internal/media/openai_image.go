package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OpenAIImageOptions 定义调用 OpenAI 规范 /images/generations 接口的请求参数。
type OpenAIImageOptions struct {
	BaseURL        string
	APIKey         string
	Model          string
	Size           string
	Quality        string
	Style          string
	ResponseFormat string
	Timeout        time.Duration
}

type openAIImageResponse struct {
	Data []struct {
		B64JSON       string `json:"b64_json"`
		URL           string `json:"url"`
		RevisedPrompt string `json:"revised_prompt"`
	} `json:"data"`
}

type openAIErrorResponse struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	} `json:"error"`
}

// resolveOpenAIImageEndpoint 根据用户填写的 Base URL 推导出标准的 images/generations 端点。
func resolveOpenAIImageEndpoint(rawBaseURL string) (string, error) {
	trimmed := strings.TrimSpace(rawBaseURL)
	if trimmed == "" {
		return "", errors.New("外置生图 Base URL 不能为空")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("外置生图 Base URL 格式无效: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return "", fmt.Errorf("外置生图 Base URL 必须是有效的 http:// 或 https:// 地址: %q", trimmed)
	}

	cleanedPath := strings.TrimRight(parsed.Path, "/")
	switch {
	case strings.HasSuffix(cleanedPath, "/images/generations"):
		parsed.Path = cleanedPath
	case cleanedPath == "":
		parsed.Path = "/v1/images/generations"
	default:
		parsed.Path = cleanedPath + "/images/generations"
	}
	return parsed.String(), nil
}

// GenerateImageOpenAI 调用符合 OpenAI 规范的文生图接口，并将返回图片落盘到 media/generated/。
func (s *Store) GenerateImageOpenAI(
	ctx context.Context,
	opts OpenAIImageOptions,
	prompt string,
) (localPath string, mediaURL string, width int, height int, revisedPrompt string, err error) {
	trimmedPrompt := strings.TrimSpace(prompt)
	if trimmedPrompt == "" {
		return "", "", 0, 0, "", errors.New("生图描述不能为空")
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		return "", "", 0, 0, "", errors.New("外置生图模型名不能为空")
	}
	endpoint, err := resolveOpenAIImageEndpoint(opts.BaseURL)
	if err != nil {
		return "", "", 0, 0, "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	payload := map[string]any{
		"model":  model,
		"prompt": trimmedPrompt,
		"n":      1,
	}
	if v := strings.TrimSpace(opts.Size); v != "" {
		payload["size"] = v
	}
	if v := strings.TrimSpace(opts.Quality); v != "" {
		payload["quality"] = v
	}
	if v := strings.TrimSpace(opts.Style); v != "" {
		payload["style"] = v
	}
	if v := strings.ToLower(strings.TrimSpace(opts.ResponseFormat)); v != "" {
		payload["response_format"] = v
	}

	reqBytes, err := json.Marshal(payload)
	if err != nil {
		return "", "", 0, 0, "", fmt.Errorf("序列化外置生图请求失败: %w", err)
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	var transport http.RoundTripper
	if s.httpClient != nil && s.httpClient.Transport != nil {
		transport = s.httpClient.Transport
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return "", "", 0, 0, "", fmt.Errorf("构造外置生图请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey := strings.TrimSpace(opts.APIKey); apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", "", 0, 0, "", fmt.Errorf("调用外置生图接口失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := extractOpenAIErrorMessage(errBody)
		if msg == "" {
			msg = strings.TrimSpace(string(errBody))
		}
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return "", "", 0, 0, "", fmt.Errorf("外置生图接口调用失败 (HTTP %d): %s", resp.StatusCode, msg)
	}

	// 读取完整 JSON 响应（留足 Base64 图片冗余，限制 48MB 防异常响应耗尽内存）。
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 48*1024*1024))
	if err != nil {
		return "", "", 0, 0, "", fmt.Errorf("读取外置生图响应失败: %w", err)
	}
	var parsed openAIImageResponse
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return "", "", 0, 0, "", fmt.Errorf("解析外置生图 JSON 响应失败: %w", err)
	}
	if len(parsed.Data) == 0 {
		return "", "", 0, 0, "", errors.New("外置生图接口未返回有效图片数据（data 为空）")
	}

	first := parsed.Data[0]
	revisedPrompt = strings.TrimSpace(first.RevisedPrompt)

	if b64 := strings.TrimSpace(first.B64JSON); b64 != "" {
		imgData, mimeType, decErr := decodeDataURL(b64)
		if decErr != nil {
			return "", "", 0, 0, revisedPrompt, fmt.Errorf("解码外置生图 b64_json 失败: %w", decErr)
		}
		lp, mu, w, h, saveErr := s.SaveGeneratedImageBytes(imgData, mimeType, "openai.png")
		return lp, mu, w, h, revisedPrompt, saveErr
	}

	if imgURL := strings.TrimSpace(first.URL); imgURL != "" {
		target := imgURL
		if strings.HasPrefix(target, "//") {
			target = "https:" + target
		}
		endpointURL, _ := url.Parse(endpoint)
		allowedHostPort := canonicalHostPort(endpointURL)
		if _, err := validateDownloadURL(target, allowedHostPort, s.isPrivateURLAllowed()); err != nil {
			return "", "", 0, 0, revisedPrompt, fmt.Errorf("外置生图返回的图片地址被安全策略拦截: %w", err)
		}
		dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return "", "", 0, 0, revisedPrompt, fmt.Errorf("构造下载生成图片请求失败: %w", err)
		}
		dlClient := s.newSafeDownloadClient(timeout, allowedHostPort)
		dlResp, err := dlClient.Do(dlReq)
		if err != nil {
			return "", "", 0, 0, revisedPrompt, fmt.Errorf("下载外置生图结果失败: %w", err)
		}
		defer dlResp.Body.Close()

		if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
			return "", "", 0, 0, revisedPrompt, fmt.Errorf("下载外置生图结果失败 (HTTP %d)", dlResp.StatusCode)
		}
		imgData, err := io.ReadAll(io.LimitReader(dlResp.Body, MaxDownloadBytes+1))
		if err != nil {
			return "", "", 0, 0, revisedPrompt, fmt.Errorf("读取外置生图图片字节失败: %w", err)
		}
		if len(imgData) > MaxDownloadBytes {
			return "", "", 0, 0, revisedPrompt, errors.New("外置生图下载图片超过 15MB 限制")
		}
		mimeType := strings.TrimSpace(dlResp.Header.Get("Content-Type"))
		if mimeType == "" {
			mimeType = http.DetectContentType(imgData)
		}
		lp, mu, w, h, saveErr := s.SaveGeneratedImageBytes(imgData, mimeType, "openai")
		return lp, mu, w, h, revisedPrompt, saveErr
	}

	return "", "", 0, 0, revisedPrompt, errors.New("外置生图接口未返回有效图片数据（缺少 b64_json 与 url）")
}

func extractOpenAIErrorMessage(body []byte) string {
	var errResp openAIErrorResponse
	if err := json.Unmarshal(body, &errResp); err == nil {
		msg := strings.TrimSpace(errResp.Error.Message)
		if msg != "" {
			if errResp.Error.Type != "" {
				return fmt.Sprintf("%s: %s", errResp.Error.Type, msg)
			}
			return msg
		}
	}
	return ""
}
