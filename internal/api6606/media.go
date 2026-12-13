package api6606

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/6606ai/6606codex/internal/config"
)

type ImageSpec struct {
	Model     string `json:"model"`
	Available bool   `json:"available"`
	Endpoints struct {
		Generation string `json:"generation"`
		Edit       string `json:"edit"`
	} `json:"endpoints"`
	Parameters struct {
		Size struct {
			Values []string `json:"values"`
		} `json:"size"`
		Quality struct {
			Values []string `json:"values"`
		} `json:"quality"`
		OutputFormat struct {
			Values []string `json:"values"`
		} `json:"output_format"`
	} `json:"parameters"`
	References struct {
		Images struct {
			MaxCount int `json:"max_count"`
		} `json:"images"`
	} `json:"references"`
}

type VideoSpec struct {
	Model              string `json:"model"`
	Available          bool   `json:"available"`
	Endpoint           string `json:"endpoint"`
	ChannelDescription string `json:"channel_description"`
	ParameterNotes     string `json:"parameter_notes"`
	Parameters         struct {
		AspectRatio struct {
			Required bool     `json:"required"`
			Values   []string `json:"values"`
		} `json:"aspect_ratio"`
		Resolution struct {
			Required bool     `json:"required"`
			Values   []string `json:"values"`
		} `json:"resolution"`
		Seconds struct {
			Required bool    `json:"required"`
			Mode     string  `json:"mode"`
			Min      int     `json:"min"`
			Max      int     `json:"max"`
			Step     int     `json:"step"`
			Values   []int   `json:"values"`
		} `json:"seconds"`
		Mode struct {
			Values []string `json:"values"`
		} `json:"mode"`
	} `json:"parameters"`
	References struct {
		Image struct {
			MaxCount int `json:"max_count"`
		} `json:"image"`
		Video struct {
			MaxCount int `json:"max_count"`
		} `json:"video"`
	} `json:"references"`
}

func validateBaseURL(apiBaseURL string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if base != config.MainAPIBaseURL && base != config.CFAPIBaseURL {
		return "", errors.New("安全拦截：媒体接口仅允许访问 6606.ai 官方地址")
	}
	return base, nil
}

func FetchImageSpecs(ctx context.Context, apiBaseURL string) ([]ImageSpec, error) {
	base, err := validateBaseURL(apiBaseURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/specs/image", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "6606Codex/1.0")
	hc := &http.Client{Timeout: 20 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("获取生图模型规范失败（HTTP %d）", resp.StatusCode)
	}
	var parsed struct {
		Data []ImageSpec `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 10<<20)).Decode(&parsed); err != nil {
		return nil, err
	}
	return parsed.Data, nil
}

func FetchVideoSpecs(ctx context.Context, apiBaseURL string) ([]VideoSpec, error) {
	base, err := validateBaseURL(apiBaseURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/specs/video", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "6606Codex/1.0")
	hc := &http.Client{Timeout: 20 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("获取视频模型规范失败（HTTP %d）", resp.StatusCode)
	}
	var parsed struct {
		Data []VideoSpec `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 10<<20)).Decode(&parsed); err != nil {
		return nil, err
	}
	return parsed.Data, nil
}

type GenerateImageRequest struct {
	Model           string
	Prompt          string
	Size            string
	Quality         string
	ReferenceImages []string // 本地图片路径（不为空时走 /v1/images/edits）
	OutputDir       string
}

type GenerateImageResult struct {
	Model      string   `json:"model"`
	SavedPaths []string `json:"saved_paths"`
	RemoteURLs []string `json:"remote_urls,omitempty"`
	TaskID     string   `json:"task_id,omitempty"`
}

// GenerateImage 调用 6606 生图/改图接口（提交 POST 绝不自动重试，避免重复扣费），并将生成结果保存到本地目录。
func GenerateImage(ctx context.Context, apiBaseURL, apiKey string, in GenerateImageRequest) (*GenerateImageResult, error) {
	base, err := validateBaseURL(apiBaseURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Model) == "" {
		return nil, errors.New("必须指定生图模型")
	}
	if strings.TrimSpace(in.Prompt) == "" {
		return nil, errors.New("请提供画面提示词 prompt")
	}
	outDir := strings.TrimSpace(in.OutputDir)
	if outDir == "" {
		outDir = config.DefaultOutputDir()
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建输出目录失败: %w", err)
	}

	var req *http.Request
	if len(in.ReferenceImages) > 0 {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("model", in.Model)
		_ = w.WriteField("prompt", in.Prompt)
		if in.Size != "" {
			_ = w.WriteField("size", in.Size)
		}
		if in.Quality != "" {
			_ = w.WriteField("quality", in.Quality)
		}
		for _, imgPath := range in.ReferenceImages {
			f, ferr := os.Open(imgPath)
			if ferr != nil {
				return nil, fmt.Errorf("无法读取参考图 %s: %w", imgPath, ferr)
			}
			part, perr := w.CreateFormFile("image", filepath.Base(imgPath))
			if perr != nil {
				f.Close()
				return nil, perr
			}
			if _, cerr := io.Copy(part, f); cerr != nil {
				f.Close()
				return nil, cerr
			}
			f.Close()
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/images/edits", &buf)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", w.FormDataContentType())
	} else {
		payload := map[string]any{
			"model":  in.Model,
			"prompt": in.Prompt,
			"n":      1,
		}
		if in.Size != "" {
			payload["size"] = in.Size
		}
		if in.Quality != "" {
			payload["quality"] = in.Quality
		}
		b, _ := json.Marshal(payload)
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/images/generations", bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
	}

	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	req.Header.Set("User-Agent", "6606Codex/1.0")
	req.Header.Set("Accept", "application/json")

	hc := &http.Client{Timeout: 180 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("提交生图请求中断（为避免重复扣费未自动重试）: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("生图接口返回失败（HTTP %d）: %s", resp.StatusCode, truncateBody(body))
	}

	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("解析生图响应失败: %w", err)
	}

	// 检查是否是异步任务（返回 task_id / id 且尚无 data 数组）
	taskID := extractString(raw, "task_id", "id")
	if _, hasData := raw["data"]; !hasData && taskID != "" {
		raw, err = pollImageTask(ctx, base, apiKey, taskID, len(in.ReferenceImages) > 0)
		if err != nil {
			return nil, fmt.Errorf("异步生图任务 %s 未完成: %w", taskID, err)
		}
	}

	res := &GenerateImageResult{
		Model:  in.Model,
		TaskID: taskID,
	}
	stamp := time.Now().Format("20060102-150405")
	if dataArr, ok := raw["data"].([]any); ok {
		for idx, item := range dataArr {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if b64, ok := obj["b64_json"].(string); ok && b64 != "" {
				imgBytes, derr := base64.StdEncoding.DecodeString(b64)
				if derr != nil {
					return nil, fmt.Errorf("解码 Base64 图片失败: %w", derr)
				}
				ext := detectImageExt(imgBytes)
				dst := filepath.Join(outDir, fmt.Sprintf("img-%s-%d%s", stamp, idx+1, ext))
				if err := writeAtomic(dst, imgBytes); err != nil {
					return nil, err
				}
				res.SavedPaths = append(res.SavedPaths, dst)
				continue
			}
			if u, ok := obj["url"].(string); ok && u != "" {
				res.RemoteURLs = append(res.RemoteURLs, u)
				imgBytes, derr := downloadMediaNoAuth(ctx, u)
				if derr != nil {
					return nil, fmt.Errorf("下载生成图片失败: %w", derr)
				}
				ext := detectImageExt(imgBytes)
				dst := filepath.Join(outDir, fmt.Sprintf("img-%s-%d%s", stamp, idx+1, ext))
				if err := writeAtomic(dst, imgBytes); err != nil {
					return nil, err
				}
				res.SavedPaths = append(res.SavedPaths, dst)
			}
		}
	}
	if len(res.SavedPaths) == 0 {
		if u := extractString(raw, "url", "image_url", "output_url"); u != "" {
			res.RemoteURLs = append(res.RemoteURLs, u)
			imgBytes, derr := downloadMediaNoAuth(ctx, u)
			if derr != nil {
				return nil, fmt.Errorf("下载生成图片失败: %w", derr)
			}
			ext := detectImageExt(imgBytes)
			dst := filepath.Join(outDir, fmt.Sprintf("img-%s-1%s", stamp, ext))
			if err := writeAtomic(dst, imgBytes); err != nil {
				return nil, err
			}
			res.SavedPaths = append(res.SavedPaths, dst)
		}
	}
	if len(res.SavedPaths) == 0 {
		return nil, fmt.Errorf("接口调用成功但未返回可保存的图片内容: %s", truncateBody(body))
	}
	return res, nil
}

func pollImageTask(ctx context.Context, base, apiKey, taskID string, isEdit bool) (map[string]any, error) {
	path := "/v1/images/generations/" + taskID
	if isEdit {
		path = "/v1/images/edits/" + taskID
	}
	hc := &http.Client{Timeout: 30 * time.Second}
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
		req.Header.Set("User-Agent", "6606Codex/1.0")
		resp, err := hc.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		var m map[string]any
		if json.Unmarshal(body, &m) != nil {
			continue
		}
		st := strings.ToLower(extractString(m, "status", "state"))
		if st == "failed" || st == "error" || st == "cancelled" {
			return nil, fmt.Errorf("任务状态 %s: %s", st, truncateBody(body))
		}
		if st == "succeeded" || st == "completed" || st == "success" {
			return m, nil
		}
		if _, ok := m["data"]; ok && st == "" {
			return m, nil
		}
	}
	return nil, errors.New("等待异步生图结果超时，请稍后使用任务号续查")
}

type GenerateVideoRequest struct {
	Model       string
	Prompt      string
	AspectRatio string
	Resolution  string
	Seconds     int
	ImageURL    string // 可选：图生视频参考图公网 URL
	OutputDir   string
}

type GenerateVideoResult struct {
	Model     string `json:"model"`
	TaskID    string `json:"task_id"`
	Status    string `json:"status"`
	SavedPath string `json:"saved_path,omitempty"`
	RemoteURL string `json:"remote_url,omitempty"`
}

// GenerateVideo 调用 6606 视频生成接口（提交 POST 绝不自动重试，拿到任务号后安全轮询并校验视频头后落盘）。
func GenerateVideo(ctx context.Context, apiBaseURL, apiKey string, in GenerateVideoRequest) (*GenerateVideoResult, error) {
	base, err := validateBaseURL(apiBaseURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Model) == "" {
		return nil, errors.New("必须指定视频模型")
	}
	if strings.TrimSpace(in.Prompt) == "" {
		return nil, errors.New("请提供视频画面提示词 prompt")
	}
	outDir := strings.TrimSpace(in.OutputDir)
	if outDir == "" {
		outDir = config.DefaultOutputDir()
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建输出目录失败: %w", err)
	}

	payload := map[string]any{
		"model":  in.Model,
		"prompt": in.Prompt,
	}
	if in.AspectRatio != "" {
		payload["aspect_ratio"] = in.AspectRatio
	}
	if in.Resolution != "" {
		payload["resolution"] = in.Resolution
	}
	if in.Seconds > 0 {
		payload["seconds"] = strconv.Itoa(in.Seconds)
	}
	if strings.TrimSpace(in.ImageURL) != "" {
		payload["input_reference"] = strings.TrimSpace(in.ImageURL)
	}

	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/videos", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "6606Codex/1.0")
	req.Header.Set("Accept", "application/json")

	// 防重复扣费：提交 POST 绝不自动重试！
	hc := &http.Client{Timeout: 60 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("提交视频生成任务时网络中断（为防重复扣费已停止自动重提，请检查 6606 后台任务记录）: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("视频任务提交失败（HTTP %d）: %s", resp.StatusCode, truncateBody(body))
	}

	var submitMap map[string]any
	if err := json.Unmarshal(body, &submitMap); err != nil {
		return nil, fmt.Errorf("解析视频任务提交响应失败: %w", err)
	}
	taskID := extractNestedString(submitMap, "id", "task_id")
	if taskID == "" {
		return nil, fmt.Errorf("视频提交未返回任务号（为防重复扣费已中止）: %s", truncateBody(body))
	}

	// 轮询任务状态（最长等待 10 分钟，每 5 秒一次）
	pollClient := &http.Client{Timeout: 30 * time.Second}
	deadline := time.Now().Add(10 * time.Minute)
	var finalMap map[string]any
	var finalStatus string
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return &GenerateVideoResult{Model: in.Model, TaskID: taskID, Status: "pending"}, ctx.Err()
		case <-time.After(5 * time.Second):
		}
		preq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/videos/"+taskID, nil)
		if err != nil {
			return &GenerateVideoResult{Model: in.Model, TaskID: taskID, Status: "unknown"}, err
		}
		preq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
		preq.Header.Set("User-Agent", "6606Codex/1.0")
		presp, err := pollClient.Do(preq)
		if err != nil {
			continue
		}
		pbody, _ := io.ReadAll(io.LimitReader(presp.Body, 10<<20))
		presp.Body.Close()
		var pm map[string]any
		if json.Unmarshal(pbody, &pm) != nil {
			continue
		}
		st := strings.ToLower(extractNestedString(pm, "status", "state"))
		if st == "failed" || st == "error" || st == "cancelled" {
			return &GenerateVideoResult{Model: in.Model, TaskID: taskID, Status: st}, fmt.Errorf("视频任务 %s 失败: %s", taskID, truncateBody(pbody))
		}
		if st == "completed" || st == "succeeded" || st == "success" {
			finalMap = pm
			finalStatus = st
			break
		}
	}
	if finalMap == nil {
		return &GenerateVideoResult{Model: in.Model, TaskID: taskID, Status: "timeout"},
			fmt.Errorf("视频任务 %s 仍在生成中（已超过 10 分钟），请勿重复提交，稍后在 6606 后台查看进度", taskID)
	}

	videoURL := extractNestedString(finalMap, "url", "video_url", "output_url", "download_url")
	var videoBytes []byte
	if videoURL != "" {
		// 外部 CDN 下载绝不携带 API Key！
		videoBytes, err = downloadMediaNoAuth(ctx, videoURL)
	}
	if len(videoBytes) == 0 {
		// 回退走 6606 代理内容端点 /v1/videos/:task_id/content
		creq, cerr := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/videos/"+taskID+"/content", nil)
		if cerr == nil {
			creq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
			creq.Header.Set("User-Agent", "6606Codex/1.0")
			cresp, derr := (&http.Client{Timeout: 180 * time.Second}).Do(creq)
			if derr == nil {
				if cresp.StatusCode == http.StatusOK {
					videoBytes, _ = io.ReadAll(io.LimitReader(cresp.Body, 300<<20))
				}
				cresp.Body.Close()
			}
		}
	}
	if len(videoBytes) < 16 {
		return &GenerateVideoResult{
			Model:     in.Model,
			TaskID:    taskID,
			Status:    finalStatus,
			RemoteURL: videoURL,
		}, fmt.Errorf("视频任务 %s 已完成，但下载视频文件失败（远程地址: %s）", taskID, videoURL)
	}
	if !looksLikeVideo(videoBytes) {
		return &GenerateVideoResult{
			Model:     in.Model,
			TaskID:    taskID,
			Status:    finalStatus,
			RemoteURL: videoURL,
		}, errors.New("下载到的内容不是合法视频文件（文件头校验未通过），已中止保存")
	}

	dst := filepath.Join(outDir, fmt.Sprintf("video-%s-%s.mp4", time.Now().Format("20060102-150405"), safeSlug(taskID)))
	if err := writeAtomic(dst, videoBytes); err != nil {
		return nil, err
	}
	return &GenerateVideoResult{
		Model:     in.Model,
		TaskID:    taskID,
		Status:    finalStatus,
		SavedPath: dst,
		RemoteURL: videoURL,
	}, nil
}

func downloadMediaNoAuth(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "6606Codex/1.0")
	hc := &http.Client{Timeout: 180 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("媒体下载失败（HTTP %d）", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 300<<20))
}

func writeAtomic(dst string, data []byte) error {
	if len(data) == 0 {
		return errors.New("媒体文件内容为空")
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func detectImageExt(b []byte) string {
	if len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
		return ".png"
	}
	if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		return ".jpg"
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return ".webp"
	}
	return ".png"
}

func looksLikeVideo(b []byte) bool {
	if len(b) >= 12 && string(b[4:8]) == "ftyp" { // MP4 / MOV
		return true
	}
	if len(b) >= 4 && bytes.Equal(b[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) { // WebM / MKV
		return true
	}
	return false
}

func extractString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func extractNestedString(m map[string]any, keys ...string) string {
	if s := extractString(m, keys...); s != "" {
		return s
	}
	for _, sub := range []string{"data", "result", "output"} {
		if inner, ok := m[sub].(map[string]any); ok {
			if s := extractNestedString(inner, keys...); s != "" {
				return s
			}
		}
	}
	return ""
}

func safeSlug(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 24 {
			break
		}
	}
	if b.Len() == 0 {
		return "task"
	}
	return b.String()
}

func truncateBody(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}
