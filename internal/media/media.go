package media

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"geminipet/internal/fsutil"
	"geminipet/stickers"
)

const (
	// MaxDownloadBytes 限制从 QQ 富媒体链接下载单张图片的最大体积（15MB）。
	MaxDownloadBytes = 15 * 1024 * 1024
	// MaxQQUploadBytes 限制 QQ 官方 Bot Base64 直传体积阈值（3.5MB，留足 Base64 膨胀余量）。
	MaxQQUploadBytes = 3500 * 1024
	// MaxQQUntouchedGIF 保留 GIF 动图原件的体积上限（4MB）。
	MaxQQUntouchedGIF = 4 * 1024 * 1024
)

// Sticker 描述本地表情包图库条目。
type Sticker struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Tags      []string `json:"tags"`
	FileName  string   `json:"fileName"`
	URL       string   `json:"url"`
	Builtin   bool     `json:"builtin"`
	CreatedAt string   `json:"createdAt"`
}

// SavedMedia 描述已落盘的入站或导入图片信息。
type SavedMedia struct {
	LocalPath      string `json:"localPath"`
	SandboxRelPath string `json:"sandboxRelPath,omitempty"`
	URL            string `json:"url"`
	FileName       string `json:"fileName"`
	MimeType       string `json:"mimeType"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
}

// Store 统一管理 inbox、generated 与 stickers 目录及 HTTP 静态服务。
type Store struct {
	mediaDir         string
	httpClient       *http.Client
	allowPrivateURLs bool

	mu       sync.RWMutex
	stickers []Sticker
}

// NewStore 创建媒体仓库，并自动创建目录与植入初始星汐表情包。
func NewStore(mediaDir string) (*Store, error) {
	cleaned := filepath.Clean(strings.TrimSpace(mediaDir))
	if cleaned == "" || cleaned == "." {
		return nil, errors.New("媒体目录路径不能为空")
	}
	for _, sub := range []string{"inbox", "generated", "stickers"} {
		if err := os.MkdirAll(filepath.Join(cleaned, sub), 0o755); err != nil {
			return nil, fmt.Errorf("创建媒体子目录失败 (%s): %w", sub, err)
		}
	}
	s := &Store{
		mediaDir:   cleaned,
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
	if err := s.EnsureSeeded(); err != nil {
		return nil, err
	}
	return s, nil
}

// SetAllowPrivateURLs 控制是否放行内网/回环地址下载（默认关闭以防 SSRF，仅限本地测试或显式受信任环境启用）。
func (s *Store) SetAllowPrivateURLs(allow bool) {
	s.mu.Lock()
	s.allowPrivateURLs = allow
	s.mu.Unlock()
}

func (s *Store) isPrivateURLAllowed() bool {
	s.mu.RLock()
	v := s.allowPrivateURLs
	s.mu.RUnlock()
	return v
}

// EnsureSeeded 在首次启动或贴纸清单为空时，将内置 6 张星汐贴纸植入本地目录。
func (s *Store) EnsureSeeded() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idxPath := s.stickersIndexPath()
	if raw, err := os.ReadFile(idxPath); err == nil {
		var loaded []Sticker
		if uErr := json.Unmarshal(raw, &loaded); uErr == nil && len(loaded) > 0 {
			for i := range loaded {
				if loaded[i].Tags == nil {
					loaded[i].Tags = []string{}
				}
				if loaded[i].URL == "" && loaded[i].FileName != "" {
					loaded[i].URL = "/media/stickers/" + loaded[i].FileName
				}
			}
			s.stickers = loaded
			return nil
		}
	}

	nowISO := time.Now().UTC().Format(time.RFC3339)
	seeded := make([]Sticker, 0, len(stickers.BuiltinManifest))
	for _, meta := range stickers.BuiltinManifest {
		data, err := stickers.EmbeddedFS.ReadFile(meta.FileName)
		if err != nil {
			return fmt.Errorf("读取内置表情包失败 (%s): %w", meta.FileName, err)
		}
		dest := filepath.Join(s.stickersDir(), meta.FileName)
		if err := fsutil.AtomicWriteFile(dest, data, 0o644); err != nil {
			return fmt.Errorf("写出内置表情包失败 (%s): %w", dest, err)
		}
		tags := append([]string(nil), meta.Tags...)
		if tags == nil {
			tags = []string{}
		}
		seeded = append(seeded, Sticker{
			ID:        meta.ID,
			Name:      meta.Name,
			Tags:      tags,
			FileName:  meta.FileName,
			URL:       "/media/stickers/" + meta.FileName,
			Builtin:   true,
			CreatedAt: nowISO,
		})
	}
	s.stickers = seeded
	return s.saveStickersLocked()
}

// ListStickers 返回全部表情包列表副本。
func (s *Store) ListStickers() []Sticker {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Sticker, len(s.stickers))
	copy(out, s.stickers)
	return out
}

// GetSticker 按 ID 获取单张表情包详情。
func (s *Store) GetSticker(id string) (Sticker, bool) {
	target := strings.TrimSpace(id)
	if target == "" {
		return Sticker{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, st := range s.stickers {
		if st.ID == target {
			return st, true
		}
	}
	return Sticker{}, false
}

// StickerLocalPath 返回表情包对应的本地文件路径。
func (s *Store) StickerLocalPath(st Sticker) string {
	return filepath.Join(s.stickersDir(), filepath.Base(st.FileName))
}

// AddStickerFromDataURL 从前端上传的 DataURL/Base64 添加自定义表情包。
func (s *Store) AddStickerFromDataURL(name string, tags []string, dataURL, fileName string) (Sticker, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return Sticker{}, errors.New("表情包名称不能为空")
	}
	data, mimeType, err := decodeDataURL(dataURL)
	if err != nil {
		return Sticker{}, err
	}
	return s.saveStickerBytes(trimmedName, tags, data, mimeType, fileName)
}

// SaveMediaAsSticker 将现有聊天中的图片（如 AI 现画插画）一键收藏进表情包库。
func (s *Store) SaveMediaAsSticker(mediaURL, name string, tags []string) (Sticker, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		trimmedName = "星汐收藏贴纸"
	}
	localPath, err := s.ResolveMediaURLToLocalPath(mediaURL)
	if err != nil {
		return Sticker{}, err
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		return Sticker{}, fmt.Errorf("读取媒体文件失败: %w", err)
	}
	mimeType := http.DetectContentType(data)
	return s.saveStickerBytes(trimmedName, tags, data, mimeType, filepath.Base(localPath))
}

func (s *Store) saveStickerBytes(name string, tags []string, data []byte, mimeType, origName string) (Sticker, error) {
	if len(data) == 0 {
		return Sticker{}, errors.New("表情包图片数据不能为空")
	}
	if len(data) > MaxDownloadBytes {
		return Sticker{}, errors.New("表情包图片体积超过 15MB 上限")
	}
	detectedMime, err := validateImageMagic(data)
	if err != nil {
		return Sticker{}, fmt.Errorf("表情包文件校验失败: %w", err)
	}
	ext := inferImageExtension(origName, detectedMime, data)
	id := newShortID("stk")
	fileName := id + ext
	dest := filepath.Join(s.stickersDir(), fileName)
	if err := fsutil.AtomicWriteFile(dest, data, 0o644); err != nil {
		return Sticker{}, fmt.Errorf("保存表情包文件失败: %w", err)
	}

	cleanTags := normalizeTags(tags)
	st := Sticker{
		ID:        id,
		Name:      name,
		Tags:      cleanTags,
		FileName:  fileName,
		URL:       "/media/stickers/" + fileName,
		Builtin:   false,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.stickers = append(s.stickers, st)
	if err := s.saveStickersLocked(); err != nil {
		return Sticker{}, err
	}
	return st, nil
}

// DeleteSticker 从表情包库删除指定条目并移除本地文件。
func (s *Store) DeleteSticker(id string) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return errors.New("表情包 ID 不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	var removed Sticker
	for i, st := range s.stickers {
		if st.ID == target {
			idx = i
			removed = st
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("未找到表情包 %q", target)
	}

	s.stickers = append(s.stickers[:idx], s.stickers[idx+1:]...)
	if err := s.saveStickersLocked(); err != nil {
		return err
	}
	if removed.FileName != "" {
		_ = os.Remove(filepath.Join(s.stickersDir(), filepath.Base(removed.FileName)))
	}
	return nil
}

// SaveInboxFromDataURL 保存桌面端上传的入站图片到 media/inbox 与 agy sandboxDir/inbox。
func (s *Store) SaveInboxFromDataURL(dataURL, fileName, sandboxDir string) (SavedMedia, error) {
	data, mimeType, err := decodeDataURL(dataURL)
	if err != nil {
		return SavedMedia{}, err
	}
	return s.persistInboxBytes(data, mimeType, fileName, sandboxDir)
}

// SaveInboxFromURL 安全下载 QQ 入站图片到 media/inbox 与 agy sandboxDir/inbox（拦截内网/本地地址与非图片响应）。
func (s *Store) SaveInboxFromURL(ctx context.Context, rawURL, fileName, sandboxDir string) (SavedMedia, error) {
	target := strings.TrimSpace(rawURL)
	if strings.HasPrefix(target, "//") {
		target = "https:" + target
	}
	if _, err := validateDownloadURL(target, "", s.isPrivateURLAllowed()); err != nil {
		return SavedMedia{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return SavedMedia{}, fmt.Errorf("构造下载图片请求失败: %w", err)
	}
	dlClient := s.newSafeDownloadClient(30*time.Second, "")
	resp, err := dlClient.Do(req)
	if err != nil {
		return SavedMedia{}, fmt.Errorf("下载 QQ 入站图片失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SavedMedia{}, fmt.Errorf("下载 QQ 入站图片失败，HTTP 状态 %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownloadBytes+1))
	if err != nil {
		return SavedMedia{}, fmt.Errorf("读取图片响应失败: %w", err)
	}
	if len(data) == 0 {
		return SavedMedia{}, errors.New("下载到的图片数据为空")
	}
	if len(data) > MaxDownloadBytes {
		return SavedMedia{}, errors.New("入站图片体积超过 15MB 限制")
	}

	mimeType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	return s.persistInboxBytes(data, mimeType, fileName, sandboxDir)
}

func (s *Store) persistInboxBytes(data []byte, mimeType, origName, sandboxDir string) (SavedMedia, error) {
	if len(data) == 0 {
		return SavedMedia{}, errors.New("图片内容不能为空")
	}
	if len(data) > MaxDownloadBytes {
		return SavedMedia{}, errors.New("图片体积超过 15MB 限制")
	}
	detected, err := validateImageMagic(data)
	if err != nil {
		return SavedMedia{}, fmt.Errorf("入站图片内容校验失败: %w", err)
	}
	mimeType = detected

	ext := inferImageExtension(origName, mimeType, data)
	fileName := newShortID("img") + ext
	localPath := filepath.Join(s.mediaDir, "inbox", fileName)
	if err := fsutil.AtomicWriteFile(localPath, data, 0o644); err != nil {
		return SavedMedia{}, fmt.Errorf("保存入站图片失败: %w", err)
	}

	sandboxRel := ""
	if strings.TrimSpace(sandboxDir) != "" {
		sbInbox := filepath.Join(filepath.Clean(sandboxDir), "inbox")
		if err := os.MkdirAll(sbInbox, 0o755); err == nil {
			sbPath := filepath.Join(sbInbox, fileName)
			if err := fsutil.AtomicWriteFile(sbPath, data, 0o644); err == nil {
				sandboxRel = filepath.ToSlash(filepath.Join("inbox", fileName))
				PruneSandboxInbox(sandboxDir, 50)
			}
		}
	}

	s.PruneSubdir("inbox", 200)
	w, h := decodeImageDimensions(data)
	return SavedMedia{
		LocalPath:      localPath,
		SandboxRelPath: sandboxRel,
		URL:            "/media/inbox/" + fileName,
		FileName:       fileName,
		MimeType:       mimeType,
		Width:          w,
		Height:         h,
	}, nil
}

// PruneSubdir 裁剪媒体根目录下指定子目录（如 inbox、generated），仅保留最新 maxKeep 份文件。
func (s *Store) PruneSubdir(subDir string, maxKeep int) {
	cleaned := filepath.Clean(strings.TrimSpace(subDir))
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || filepath.IsAbs(cleaned) || maxKeep <= 0 {
		return
	}
	pruneDirFiles(filepath.Join(s.mediaDir, cleaned), maxKeep)
}

// PruneSandboxInbox 限制沙箱 inbox 目录保留的最新图片数量，防止长期挂机冗余堆积。
func PruneSandboxInbox(sandboxDir string, maxKeep int) {
	if strings.TrimSpace(sandboxDir) == "" || maxKeep <= 0 {
		return
	}
	pruneDirFiles(filepath.Join(filepath.Clean(sandboxDir), "inbox"), maxKeep)
}

func pruneDirFiles(dir string, maxKeep int) {
	if strings.TrimSpace(dir) == "" || maxKeep <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= maxKeep {
		return
	}
	type fileMeta struct {
		path    string
		modTime time.Time
	}
	files := make([]fileMeta, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".tmp-") {
			continue
		}
		info, iErr := entry.Info()
		if iErr != nil {
			continue
		}
		files = append(files, fileMeta{
			path:    filepath.Join(dir, entry.Name()),
			modTime: info.ModTime(),
		})
	}
	if len(files) <= maxKeep {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.After(files[j].modTime)
		}
		return files[i].path > files[j].path
	})
	for _, old := range files[maxKeep:] {
		_ = os.Remove(old.path)
	}
}

// ImportGeneratedImage 将生图产物文件安全复制到本地 media/generated/ 目录，并返回绝对路径与 URL。
func (s *Store) ImportGeneratedImage(srcPath string) (localPath string, mediaURL string, width int, height int, err error) {
	cleaned := filepath.Clean(strings.TrimSpace(srcPath))
	data, readErr := os.ReadFile(cleaned)
	if readErr != nil {
		return "", "", 0, 0, fmt.Errorf("读取 AI 生图产物失败 (%s): %w", cleaned, readErr)
	}
	if len(data) == 0 {
		return "", "", 0, 0, errors.New("AI 生图产物文件为空")
	}

	return s.SaveGeneratedImageBytes(data, http.DetectContentType(data), filepath.Base(cleaned))
}

// SaveGeneratedImageBytes 将生成图片字节安全落盘至 media/generated/ 目录，并返回绝对路径、静态 URL 与像素尺寸。
func (s *Store) SaveGeneratedImageBytes(data []byte, mimeType, origName string) (localPath string, mediaURL string, width int, height int, err error) {
	if len(data) == 0 {
		return "", "", 0, 0, errors.New("AI 生图产物数据为空")
	}
	if len(data) > MaxDownloadBytes {
		return "", "", 0, 0, errors.New("AI 生图产物大小超过 15MB 限制")
	}

	resolvedMime, validErr := validateImageMagic(data)
	if validErr != nil {
		return "", "", 0, 0, fmt.Errorf("AI 生图产物非有效图片: %w", validErr)
	}

	ext := inferImageExtension(origName, resolvedMime, data)
	fileName := newShortID("draw") + ext
	destPath := filepath.Join(s.mediaDir, "generated", fileName)
	if wErr := fsutil.AtomicWriteFile(destPath, data, 0o644); wErr != nil {
		return "", "", 0, 0, fmt.Errorf("转存 AI 现画图片失败: %w", wErr)
	}
	s.PruneSubdir("generated", 200)
	w, h := decodeImageDimensions(data)
	return destPath, "/media/generated/" + fileName, w, h, nil
}

// ResolveMediaURLToLocalPath 将 `/media/...` 映射为安全校验后的本地绝对路径。
func (s *Store) ResolveMediaURLToLocalPath(mediaURL string) (string, error) {
	trimmed := strings.TrimSpace(mediaURL)
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if !strings.HasPrefix(trimmed, "/media/") {
		return "", fmt.Errorf("非法的媒体路径: %q", mediaURL)
	}
	rel := strings.TrimPrefix(trimmed, "/media/")
	relClean := filepath.Clean(filepath.FromSlash(rel))
	if relClean == "." || relClean == ".." || strings.HasPrefix(relClean, ".."+string(filepath.Separator)) || filepath.IsAbs(relClean) {
		return "", fmt.Errorf("禁止访问越权路径: %q", mediaURL)
	}
	fullPath := filepath.Join(s.mediaDir, relClean)
	absRoot, err := filepath.Abs(s.mediaDir)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(fullPath)
	if err != nil {
		return "", err
	}
	if absTarget != absRoot && !strings.HasPrefix(absTarget, absRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("路径超出媒体根目录: %q", mediaURL)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		realRoot = absRoot
	}
	realTarget, err := filepath.EvalSymlinks(absTarget)
	if err != nil {
		return "", fmt.Errorf("媒体文件不存在: %q", mediaURL)
	}
	if realTarget == realRoot || !strings.HasPrefix(realTarget, realRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("禁止访问符号链接越权路径: %q", mediaURL)
	}
	info, err := os.Stat(realTarget)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return "", fmt.Errorf("媒体文件不存在: %q", mediaURL)
	}
	return realTarget, nil
}

// PrepareBytesForQQ 准备用于 QQ /files Base64 直传的图片字节；超限时自动缩放到 3.5MB 以内。
func (s *Store) PrepareBytesForQQ(localPath string) (string, []byte, error) {
	cleaned := filepath.Clean(strings.TrimSpace(localPath))
	data, err := os.ReadFile(cleaned)
	if err != nil {
		return "", nil, fmt.Errorf("读取待发送图片失败: %w", err)
	}
	if len(data) == 0 {
		return "", nil, errors.New("待发送图片为空")
	}

	ext := strings.ToLower(filepath.Ext(cleaned))
	fileName := filepath.Base(cleaned)
	if ext == ".gif" && len(data) <= MaxQQUntouchedGIF {
		return fileName, data, nil
	}
	if len(data) <= MaxQQUploadBytes {
		return fileName, data, nil
	}

	img, _, decErr := image.Decode(bytes.NewReader(data))
	if decErr != nil {
		return "", nil, fmt.Errorf("图片超过 3.5MB 且无法解码压缩 (%s): %w", fileName, decErr)
	}

	current := img
	for attempt := 0; attempt < 6; attempt++ {
		if current.Bounds().Dx() > 1600 || current.Bounds().Dy() > 1600 || attempt > 0 {
			scale := 0.78
			if attempt == 0 {
				maxDim := max(current.Bounds().Dx(), current.Bounds().Dy())
				if maxDim > 1600 {
					scale = 1600.0 / float64(maxDim)
				}
			}
			current = resizeImageNearestOrBox(current, scale)
		}
		for _, q := range []int{85, 72, 58} {
			var buf bytes.Buffer
			if encErr := jpeg.Encode(&buf, current, &jpeg.Options{Quality: q}); encErr == nil {
				if buf.Len() <= MaxQQUploadBytes {
					base := strings.TrimSuffix(fileName, ext)
					return base + ".jpg", buf.Bytes(), nil
				}
			}
		}
	}
	return "", nil, errors.New("压缩后图片仍超出 QQ 平台直传大小限制")
}

// HTTPHandler 提供 `/media/...` 本地图片只读静态服务，用于 Wails AssetServer.Handler。
func (s *Store) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/media/") {
			http.NotFound(w, r)
			return
		}
		localPath, err := s.ResolveMediaURLToLocalPath(r.URL.Path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if ct := mime.TypeByExtension(filepath.Ext(localPath)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		http.ServeFile(w, r, localPath)
	})
}

func (s *Store) stickersDir() string {
	return filepath.Join(s.mediaDir, "stickers")
}

func (s *Store) stickersIndexPath() string {
	return filepath.Join(s.stickersDir(), "index.json")
}

func (s *Store) saveStickersLocked() error {
	raw, err := json.MarshalIndent(s.stickers, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化表情包清单失败: %w", err)
	}
	raw = append(raw, '\n')
	return fsutil.AtomicWriteFile(s.stickersIndexPath(), raw, 0o644)
}

func decodeDataURL(raw string) ([]byte, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", errors.New("图片内容不能为空")
	}
	if strings.HasPrefix(trimmed, "data:") {
		commaIdx := strings.IndexByte(trimmed, ',')
		if commaIdx < 0 {
			return nil, "", errors.New("非法的 DataURL 格式")
		}
		header := trimmed[len("data:"):commaIdx]
		payload := trimmed[commaIdx+1:]
		mimeType := "application/octet-stream"
		isBase64 := false
		for i, part := range strings.Split(header, ";") {
			p := strings.TrimSpace(part)
			if i == 0 && p != "" && !strings.EqualFold(p, "base64") {
				mimeType = p
			} else if strings.EqualFold(p, "base64") {
				isBase64 = true
			}
		}
		if !isBase64 {
			return nil, "", errors.New("仅支持 Base64 编码的图片 DataURL")
		}
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, "", fmt.Errorf("解码图片 Base64 失败: %w", err)
		}
		return data, mimeType, nil
	}

	data, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, "", fmt.Errorf("解码 Base64 图片失败: %w", err)
	}
	return data, http.DetectContentType(data), nil
}

func inferImageExtension(fileName, mimeType string, data []byte) string {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if mt == "" || mt == "application/octet-stream" {
		mt = strings.ToLower(http.DetectContentType(data))
	}
	switch {
	case strings.Contains(mt, "png"):
		return ".png"
	case strings.Contains(mt, "gif"):
		return ".gif"
	case strings.Contains(mt, "webp"):
		return ".webp"
	case strings.Contains(mt, "jpeg"), strings.Contains(mt, "jpg"):
		return ".jpg"
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		if ext == ".jpeg" {
			return ".jpg"
		}
		return ext
	}
	return ".png"
}

func decodeImageDimensions(data []byte) (int, int) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func resizeImageNearestOrBox(src image.Image, scale float64) image.Image {
	if src == nil || scale <= 0 {
		return src
	}
	bounds := src.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return src
	}
	dstW := max(1, int(float64(srcW)*scale))
	dstH := max(1, int(float64(srcH)*scale))
	if dstW == srcW && dstH == srcH {
		return src
	}

	// 先将任意解码格式统一为 RGBA，避免高频像素读取触发接口装箱开销。
	var rgba *image.RGBA
	if direct, ok := src.(*image.RGBA); ok {
		rgba = direct
	} else {
		rgba = image.NewRGBA(image.Rect(0, 0, srcW, srcH))
		draw.Draw(rgba, rgba.Bounds(), src, bounds.Min, draw.Src)
	}
	srcMinX := rgba.Rect.Min.X
	srcMinY := rgba.Rect.Min.Y

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))

	// 降采样采用面积加权 Box Filter，消除锯齿与摩尔纹；升采样采用双线性插值保证平滑过渡。
	if dstW < srcW || dstH < srcH {
		type span struct {
			start int
			end   int
		}
		xSpans := make([]span, dstW)
		xScale := float64(srcW) / float64(dstW)
		for dx := 0; dx < dstW; dx++ {
			sx0 := float64(dx) * xScale
			sx1 := float64(dx+1) * xScale
			ix0 := max(0, int(math.Floor(sx0)))
			ix1 := min(srcW-1, max(ix0, int(math.Ceil(sx1))-1))
			xSpans[dx] = span{start: ix0, end: ix1}
		}

		yScale := float64(srcH) / float64(dstH)
		for dy := 0; dy < dstH; dy++ {
			sy0 := float64(dy) * yScale
			sy1 := float64(dy+1) * yScale
			iy0 := max(0, int(math.Floor(sy0)))
			iy1 := min(srcH-1, max(iy0, int(math.Ceil(sy1))-1))

			dstRow := dy * dst.Stride
			for dx := 0; dx < dstW; dx++ {
				sx0 := float64(dx) * xScale
				sx1 := float64(dx+1) * xScale
				xs := xSpans[dx]

				var sumR, sumG, sumB, sumA, totalW float64
				for sy := iy0; sy <= iy1; sy++ {
					wy := math.Min(sy1, float64(sy+1)) - math.Max(sy0, float64(sy))
					if wy <= 0 {
						continue
					}
					srcRow := (sy+srcMinY-rgba.Rect.Min.Y)*rgba.Stride + (srcMinX-rgba.Rect.Min.X)*4
					for sx := xs.start; sx <= xs.end; sx++ {
						wx := math.Min(sx1, float64(sx+1)) - math.Max(sx0, float64(sx))
						if wx <= 0 {
							continue
						}
						w := wx * wy
						off := srcRow + sx*4
						sumR += float64(rgba.Pix[off]) * w
						sumG += float64(rgba.Pix[off+1]) * w
						sumB += float64(rgba.Pix[off+2]) * w
						sumA += float64(rgba.Pix[off+3]) * w
						totalW += w
					}
				}

				outOff := dstRow + dx*4
				if totalW > 0 {
					inv := 1.0 / totalW
					dst.Pix[outOff] = clampUint8(sumR * inv)
					dst.Pix[outOff+1] = clampUint8(sumG * inv)
					dst.Pix[outOff+2] = clampUint8(sumB * inv)
					dst.Pix[outOff+3] = clampUint8(sumA * inv)
				}
			}
		}
		return dst
	}

	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)
	for dy := 0; dy < dstH; dy++ {
		fy := (float64(dy)+0.5)*yRatio - 0.5
		if fy < 0 {
			fy = 0
		} else if fy > float64(srcH-1) {
			fy = float64(srcH - 1)
		}
		y0 := int(math.Floor(fy))
		y1 := min(srcH-1, y0+1)
		wy := fy - float64(y0)
		wy0 := 1.0 - wy

		row0 := (y0+srcMinY-rgba.Rect.Min.Y)*rgba.Stride + (srcMinX-rgba.Rect.Min.X)*4
		row1 := (y1+srcMinY-rgba.Rect.Min.Y)*rgba.Stride + (srcMinX-rgba.Rect.Min.X)*4
		dstRow := dy * dst.Stride

		for dx := 0; dx < dstW; dx++ {
			fx := (float64(dx)+0.5)*xRatio - 0.5
			if fx < 0 {
				fx = 0
			} else if fx > float64(srcW-1) {
				fx = float64(srcW - 1)
			}
			x0 := int(math.Floor(fx))
			x1 := min(srcW-1, x0+1)
			wx := fx - float64(x0)
			wx0 := 1.0 - wx

			w00 := wx0 * wy0
			w10 := wx * wy0
			w01 := wx0 * wy
			w11 := wx * wy

			o00 := row0 + x0*4
			o10 := row0 + x1*4
			o01 := row1 + x0*4
			o11 := row1 + x1*4

			outOff := dstRow + dx*4
			dst.Pix[outOff] = clampUint8(float64(rgba.Pix[o00])*w00 + float64(rgba.Pix[o10])*w10 + float64(rgba.Pix[o01])*w01 + float64(rgba.Pix[o11])*w11)
			dst.Pix[outOff+1] = clampUint8(float64(rgba.Pix[o00+1])*w00 + float64(rgba.Pix[o10+1])*w10 + float64(rgba.Pix[o01+1])*w01 + float64(rgba.Pix[o11+1])*w11)
			dst.Pix[outOff+2] = clampUint8(float64(rgba.Pix[o00+2])*w00 + float64(rgba.Pix[o10+2])*w10 + float64(rgba.Pix[o01+2])*w01 + float64(rgba.Pix[o11+2])*w11)
			dst.Pix[outOff+3] = clampUint8(float64(rgba.Pix[o00+3])*w00 + float64(rgba.Pix[o10+3])*w10 + float64(rgba.Pix[o01+3])*w01 + float64(rgba.Pix[o11+3])*w11)
		}
	}
	return dst
}

func clampUint8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func normalizeTags(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		trimmed := strings.TrimSpace(t)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func validateImageMagic(data []byte) (string, error) {
	detected := strings.ToLower(strings.TrimSpace(http.DetectContentType(data)))
	if idx := strings.Index(detected, ";"); idx >= 0 {
		detected = strings.TrimSpace(detected[:idx])
	}
	switch detected {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return detected, nil
	default:
		return "", fmt.Errorf("不支持的文件类型 %q（仅允许 PNG/JPG/GIF/WebP 图片）", detected)
	}
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
		if ip4[0] == 0 {
			return true
		}
		// RFC 6598 CGNAT 100.64.0.0/10
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

func canonicalHostPort(u *url.URL) string {
	if u == nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return ""
	}
	port := strings.TrimSpace(u.Port())
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	return net.JoinHostPort(host, port)
}

func validateDownloadURL(rawURL, allowedHostPort string, allowPrivate bool) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("非法的图片下载地址: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if (scheme != "http" && scheme != "https") || host == "" {
		return nil, fmt.Errorf("不支持的图片下载地址: %q", rawURL)
	}
	if allowPrivate {
		return parsed, nil
	}
	if allowedHostPort != "" && strings.EqualFold(canonicalHostPort(parsed), allowedHostPort) {
		return parsed, nil
	}
	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") {
		return nil, fmt.Errorf("禁止下载本机或内网域名资源: %q", host)
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return nil, fmt.Errorf("禁止下载内网或回环地址资源: %q", host)
	}
	return parsed, nil
}

func (s *Store) newSafeDownloadClient(timeout time.Duration, allowedHostPort string) *http.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	allowPrivate := s.isPrivateURLAllowed()
	if allowPrivate && s.httpClient != nil && s.httpClient.Transport != nil {
		return &http.Client{
			Timeout:   timeout,
			Transport: s.httpClient.Transport,
		}
	}
	baseDialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if allowPrivate || (allowedHostPort != "" && strings.EqualFold(addr, allowedHostPort)) {
				return baseDialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("解析目标地址失败: %w", err)
			}
			if ip := net.ParseIP(host); ip != nil {
				if isBlockedIP(ip) {
					return nil, fmt.Errorf("禁止访问内网或回环 IP: %s", ip.String())
				}
				return baseDialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(addrs) == 0 {
				return nil, fmt.Errorf("域名未解析到可用 IP: %s", host)
			}
			var safeIP net.IP
			for _, a := range addrs {
				if isBlockedIP(a.IP) {
					return nil, fmt.Errorf("禁止访问解析至内网或回环地址的域名: %s (%s)", host, a.IP.String())
				}
				if safeIP == nil {
					safeIP = a.IP
				}
			}
			return baseDialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("图片下载重定向次数过多")
			}
			_, err := validateDownloadURL(req.URL.String(), allowedHostPort, allowPrivate)
			return err
		},
	}
}

func newShortID(prefix string) string {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(buf[:]))
}
