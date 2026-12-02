package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func buildTestPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 180, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码测试 PNG 失败: %v", err)
	}
	return buf.Bytes()
}

func TestResolveOpenAIImageEndpoint(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"https://api.openai.com", "https://api.openai.com/v1/images/generations", false},
		{"https://api.openai.com/", "https://api.openai.com/v1/images/generations", false},
		{"https://api.openai.com/v1", "https://api.openai.com/v1/images/generations", false},
		{"https://api.openai.com/v1/", "https://api.openai.com/v1/images/generations", false},
		{"https://proxy.example.com/openai/v1", "https://proxy.example.com/openai/v1/images/generations", false},
		{"https://api.openai.com/v1/images/generations", "https://api.openai.com/v1/images/generations", false},
		{"http://127.0.0.1:8080/v1/images/generations/", "http://127.0.0.1:8080/v1/images/generations", false},
		{"", "", true},
		{"ftp://example.com/v1", "", true},
		{"not-a-url", "", true},
	}
	for _, tc := range cases {
		got, err := resolveOpenAIImageEndpoint(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("resolveOpenAIImageEndpoint(%q) 期望报错，实际返回 %q", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("resolveOpenAIImageEndpoint(%q) 意外报错: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("resolveOpenAIImageEndpoint(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGenerateImageOpenAIBase64AndEmptyOptionalFields(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}
	pngBytes := buildTestPNGBytes(t, 4, 3)
	b64 := base64.StdEncoding.EncodeToString(pngBytes)

	var gotAuth string
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("解码请求 JSON 失败: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"created": 123456,
			"data": []map[string]any{
				{
					"b64_json":       b64,
					"revised_prompt": "revised starry girl",
				},
			},
		})
	}))
	defer srv.Close()

	localPath, mediaURL, w, h, revised, err := store.GenerateImageOpenAI(context.Background(), OpenAIImageOptions{
		BaseURL:        srv.URL + "/v1",
		APIKey:         "sk-secret-key",
		Model:          "gpt-image-2.6",
		Size:           "1024x1536",
		Quality:        "",
		Style:          "",
		ResponseFormat: "",
		Timeout:        10 * time.Second,
	}, "星空下的星汐")
	if err != nil {
		t.Fatalf("GenerateImageOpenAI 失败: %v", err)
	}
	if gotPath != "/v1/images/generations" {
		t.Fatalf("请求路径不符合预期: %q", gotPath)
	}
	if gotAuth != "Bearer sk-secret-key" {
		t.Fatalf("Authorization 头不符合预期: %q", gotAuth)
	}
	for _, omitted := range []string{"quality", "style", "response_format"} {
		if _, exists := gotBody[omitted]; exists {
			t.Fatalf("未设置的选填参数 %q 不应出现在请求体中: %+v", omitted, gotBody)
		}
	}
	if gotBody["model"] != "gpt-image-2.6" || gotBody["size"] != "1024x1536" {
		t.Fatalf("请求体参数异常: %+v", gotBody)
	}
	if w != 4 || h != 3 || revised != "revised starry girl" {
		t.Fatalf("返回宽高或 revisedPrompt 异常: w=%d h=%d revised=%q", w, h, revised)
	}
	if !strings.HasPrefix(mediaURL, "/media/generated/") {
		t.Fatalf("mediaURL 路径异常: %q", mediaURL)
	}
	savedBytes, err := os.ReadFile(localPath)
	if err != nil || !bytes.Equal(savedBytes, pngBytes) {
		t.Fatalf("落盘图片内容与原 PNG 不一致: err=%v", err)
	}
}

func TestGenerateImageOpenAIURLDownloadNoAuthAndError(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}
	pngBytes := buildTestPNGBytes(t, 2, 5)

	var seenAuthHeader bool
	var gotNoSizeBody map[string]any
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/download/img.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
			return
		}
		if r.URL.Path == "/v1/images/generations" {
			if r.Header.Get("Authorization") != "" {
				seenAuthHeader = true
			}
			_ = json.NewDecoder(r.Body).Decode(&gotNoSizeBody)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"url": srv.URL + "/download/img.png"},
				},
			})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"message": "invalid api key",
				"type":    "invalid_request_error",
			},
		})
	}))
	defer srv.Close()

	// 空 APIKey 且不传 Size 应不发 Authorization 与 size，并通过 URL 二次下载落盘
	localPath, mediaURL, w, h, _, err := store.GenerateImageOpenAI(context.Background(), OpenAIImageOptions{
		BaseURL: srv.URL,
		APIKey:  "",
		Model:   "dall-e-3",
	}, "海边咖啡杯")
	if err != nil {
		t.Fatalf("URL 模式 GenerateImageOpenAI 失败: %v", err)
	}
	if seenAuthHeader {
		t.Fatalf("APIKey 为空时不应携带 Authorization 头")
	}
	if _, hasSize := gotNoSizeBody["size"]; hasSize {
		t.Fatalf("未传 Size 时请求体不应包含 size 字段: %+v", gotNoSizeBody)
	}
	if w != 2 || h != 5 || !strings.HasPrefix(mediaURL, "/media/generated/") {
		t.Fatalf("下载落盘返回异常: w=%d h=%d url=%q", w, h, mediaURL)
	}
	if _, err := os.Stat(localPath); err != nil {
		t.Fatalf("生成文件不存在: %v", err)
	}

	// 非 2xx OpenAI JSON 错误体应清晰透传
	_, _, _, _, _, err = store.GenerateImageOpenAI(context.Background(), OpenAIImageOptions{
		BaseURL: srv.URL + "/custom/images/generations",
		Model:   "dall-e-3",
	}, "错误测试")
	if err == nil || !strings.Contains(err.Error(), "HTTP 400") || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("期望透传 HTTP 400 与 OpenAI 错误描述，实际得到: %v", err)
	}
}
