package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/6606ai/6606codex/internal/api6606"
	"github.com/6606ai/6606codex/internal/config"
	"github.com/6606ai/6606codex/internal/secret"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type Server struct {
	in  io.Reader
	out io.Writer
}

func New(in io.Reader, out io.Writer) *Server {
	return &Server{in: in, out: out}
}

func (s *Server) Serve(ctx context.Context) error {
	scanner := bufio.NewScanner(s.in)
	scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)
	enc := json.NewEncoder(s.out)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "JSON 解析失败"},
			})
			continue
		}
		// Notification（无 id）无需返回响应
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		resp := s.handle(ctx, &req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) handle(ctx context.Context, req *rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		proto := "2024-11-05"
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if json.Unmarshal(req.Params, &p) == nil && p.ProtocolVersion != "" {
			proto = p.ProtocolVersion
		}
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    config.MCPServerName,
					"version": "1.0.0",
				},
			},
		}
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": toolDefinitions()}}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "无效的工具调用参数"},
			}
		}
		res, isErr := s.callTool(ctx, params.Name, params.Arguments)
		textBytes, _ := json.MarshalIndent(res, "", "  ")
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": string(textBytes)},
				},
				"isError": isErr,
			},
		}
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "不支持的 MCP 方法: " + req.Method},
		}
	}
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "cwj_get_media_config",
			"description": "查询用户在「6606 Codex 专属管家」里配置的生图分组与视频分组状态、默认模型与交互模式（ask=先问用户选哪个模型，default=直接用默认模型）。出图或出视频前应先调用此工具。",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			"name":        "cwj_list_image_models",
			"description": "使用用户配置的 6606 生图分组密钥，实时拉取该分组当前可用的全部生图模型及其支持的比例、画质和参考图数量规范。",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			"name":        "cwj_generate_image",
			"description": "使用 6606 生图分组密钥生成或编辑图片，并自动下载保存到本地目录。提交后若失败请勿擅自重试。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt": map[string]any{
						"type":        "string",
						"description": "图片生成或编辑的详细提示词",
					},
					"model": map[string]any{
						"type":        "string",
						"description": "要使用的生图模型 ID；省略时仅在用户已配置默认生图模型时使用默认模型",
					},
					"size": map[string]any{
						"type":        "string",
						"description": "图片比例或尺寸，例如 1:1、16:9、9:16、3:4、4:3",
					},
					"quality": map[string]any{
						"type":        "string",
						"description": "画质或清晰度档位（视模型规范而定，如 1K、2K、4K）",
					},
					"reference_images": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "可选：用于改图/垫图的本地图片绝对路径列表",
					},
					"output_dir": map[string]any{
						"type":        "string",
						"description": "可选：保存生成图片的本地目录，留空则保存到管家设置的默认作品目录",
					},
				},
				"required": []string{"prompt"},
			},
		},
		{
			"name":        "cwj_list_video_models",
			"description": "使用用户配置的 6606 视频分组密钥，实时拉取该分组当前可用的全部视频模型及其支持的画幅、清晰度、秒数范围与注意事项。",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			"name":        "cwj_generate_video",
			"description": "使用 6606 视频分组密钥生成视频，自动轮询任务并在完成后校验视频文件头保存到本地目录。提交后若失败或超时严禁自动重提以防重复扣费。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt": map[string]any{
						"type":        "string",
						"description": "视频画面与运镜提示词",
					},
					"model": map[string]any{
						"type":        "string",
						"description": "要使用的视频模型 ID；省略时仅在用户已配置默认视频模型时使用默认模型",
					},
					"aspect_ratio": map[string]any{
						"type":        "string",
						"description": "视频画幅比例，例如 16:9、9:16、1:1",
					},
					"resolution": map[string]any{
						"type":        "string",
						"description": "视频清晰度，例如 720p、768p、1080p",
					},
					"seconds": map[string]any{
						"type":        "integer",
						"description": "视频时长（秒），需符合模型规范允许的范围",
					},
					"image_url": map[string]any{
						"type":        "string",
						"description": "可选：图生视频参考图公网 URL",
					},
					"output_dir": map[string]any{
						"type":        "string",
						"description": "可选：保存视频的本地目录，留空则保存到管家设置的默认作品目录",
					},
				},
				"required": []string{"prompt"},
			},
		},
	}
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, bool) {
	cfg, _ := config.Load()
	switch name {
	case "cwj_get_media_config":
		_, imgErr := secret.Load(config.RoleImage)
		_, vidErr := secret.Load(config.RoleVideo)
		return map[string]any{
			"api_base_url": cfg.APIBaseURL(),
			"output_dir":   cfg.Media.OutputDir,
			"image": map[string]any{
				"configured":      imgErr == nil,
				"group_name":      cfg.Image.GroupName,
				"mode":            cfg.Media.ImageMode,
				"default_model":   cfg.Media.DefaultImageModel,
				"default_size":    cfg.Media.DefaultImageSize,
				"default_quality": cfg.Media.DefaultImageQuality,
			},
			"video": map[string]any{
				"configured":         vidErr == nil,
				"group_name":         cfg.Video.GroupName,
				"mode":               cfg.Media.VideoMode,
				"default_model":      cfg.Media.DefaultVideoModel,
				"default_aspect":     cfg.Media.DefaultVideoAspect,
				"default_resolution": cfg.Media.DefaultVideoRes,
				"default_seconds":    cfg.Media.DefaultVideoSeconds,
			},
		}, false

	case "cwj_list_image_models":
		key, err := secret.Load(config.RoleImage)
		if err != nil {
			return errObj("尚未配置 6606 生图分组密钥，请提醒用户打开「6606 Codex 专属管家」配置生图分组密钥。"), true
		}
		models, err := ListAvailableImageModels(ctx, cfg.APIBaseURL(), key)
		if err != nil {
			return errObj(secret.SanitizeError(err, key)), true
		}
		return map[string]any{
			"group_name":    cfg.Image.GroupName,
			"mode":          cfg.Media.ImageMode,
			"default_model": cfg.Media.DefaultImageModel,
			"models":        models,
		}, false

	case "cwj_generate_image":
		key, err := secret.Load(config.RoleImage)
		if err != nil {
			return errObj("尚未配置 6606 生图分组密钥，请先在「6606 Codex 专属管家」里配置。"), true
		}
		var args struct {
			Prompt          string   `json:"prompt"`
			Model           string   `json:"model"`
			Size            string   `json:"size"`
			Quality         string   `json:"quality"`
			ReferenceImages []string `json:"reference_images"`
			OutputDir       string   `json:"output_dir"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errObj("参数解析失败: " + err.Error()), true
		}
		modelName := strings.TrimSpace(args.Model)
		if modelName == "" {
			if cfg.Media.DefaultImageModel != "" {
				modelName = cfg.Media.DefaultImageModel
			} else {
				return errObj("未指定生图模型且用户未配置默认生图模型，请先调用 cwj_list_image_models 并询问用户使用哪个生图模型。"), true
			}
		}
		size := strings.TrimSpace(args.Size)
		if size == "" {
			size = cfg.Media.DefaultImageSize
		}
		quality := strings.TrimSpace(args.Quality)
		if quality == "" {
			quality = cfg.Media.DefaultImageQuality
		}
		outDir := strings.TrimSpace(args.OutputDir)
		if outDir == "" {
			outDir = cfg.Media.OutputDir
		}
		res, err := api6606.GenerateImage(ctx, cfg.APIBaseURL(), key, api6606.GenerateImageRequest{
			Model:           modelName,
			Prompt:          args.Prompt,
			Size:            size,
			Quality:         quality,
			ReferenceImages: args.ReferenceImages,
			OutputDir:       outDir,
		})
		if err != nil {
			return errObj(secret.SanitizeError(err, key)), true
		}
		return res, false

	case "cwj_list_video_models":
		key, err := secret.Load(config.RoleVideo)
		if err != nil {
			return errObj("尚未配置 6606 视频分组密钥，请提醒用户打开「6606 Codex 专属管家」配置视频分组密钥。"), true
		}
		models, err := ListAvailableVideoModels(ctx, cfg.APIBaseURL(), key)
		if err != nil {
			return errObj(secret.SanitizeError(err, key)), true
		}
		return map[string]any{
			"group_name":    cfg.Video.GroupName,
			"mode":          cfg.Media.VideoMode,
			"default_model": cfg.Media.DefaultVideoModel,
			"models":        models,
		}, false

	case "cwj_generate_video":
		key, err := secret.Load(config.RoleVideo)
		if err != nil {
			return errObj("尚未配置 6606 视频分组密钥，请先在「6606 Codex 专属管家」里配置。"), true
		}
		var args struct {
			Prompt      string `json:"prompt"`
			Model       string `json:"model"`
			AspectRatio string `json:"aspect_ratio"`
			Resolution  string `json:"resolution"`
			Seconds     int    `json:"seconds"`
			ImageURL    string `json:"image_url"`
			OutputDir   string `json:"output_dir"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errObj("参数解析失败: " + err.Error()), true
		}
		modelName := strings.TrimSpace(args.Model)
		if modelName == "" {
			if cfg.Media.DefaultVideoModel != "" {
				modelName = cfg.Media.DefaultVideoModel
			} else {
				return errObj("未指定视频模型且用户未配置默认视频模型，请先调用 cwj_list_video_models 并询问用户使用哪个视频模型。"), true
			}
		}
		aspect := strings.TrimSpace(args.AspectRatio)
		if aspect == "" {
			aspect = cfg.Media.DefaultVideoAspect
		}
		resStr := strings.TrimSpace(args.Resolution)
		if resStr == "" {
			resStr = cfg.Media.DefaultVideoRes
		}
		secs := args.Seconds
		if secs <= 0 {
			secs = cfg.Media.DefaultVideoSeconds
		}
		outDir := strings.TrimSpace(args.OutputDir)
		if outDir == "" {
			outDir = cfg.Media.OutputDir
		}
		// 若能拿到实时规范，自动校正不支持的清晰度或越界秒数
		if specs, serr := api6606.FetchVideoSpecs(ctx, cfg.APIBaseURL()); serr == nil {
			for _, sp := range specs {
				if strings.EqualFold(sp.Model, modelName) {
					if len(sp.Parameters.Resolution.Values) > 0 && !containsIgnoreCase(sp.Parameters.Resolution.Values, resStr) {
						resStr = sp.Parameters.Resolution.Values[0]
					}
					if len(sp.Parameters.AspectRatio.Values) > 0 && !containsIgnoreCase(sp.Parameters.AspectRatio.Values, aspect) {
						aspect = sp.Parameters.AspectRatio.Values[0]
					}
					if sp.Parameters.Seconds.Min > 0 && secs < sp.Parameters.Seconds.Min {
						secs = sp.Parameters.Seconds.Min
					}
					if sp.Parameters.Seconds.Max > 0 && secs > sp.Parameters.Seconds.Max {
						secs = sp.Parameters.Seconds.Max
					}
					break
				}
			}
		}
		res, err := api6606.GenerateVideo(ctx, cfg.APIBaseURL(), key, api6606.GenerateVideoRequest{
			Model:       modelName,
			Prompt:      args.Prompt,
			AspectRatio: aspect,
			Resolution:  resStr,
			Seconds:     secs,
			ImageURL:    args.ImageURL,
			OutputDir:   outDir,
		})
		if err != nil {
			return map[string]any{
				"error":  secret.SanitizeError(err, key),
				"result": res,
			}, true
		}
		return res, false

	default:
		return errObj(fmt.Sprintf("未知工具: %s", name)), true
	}
}

type ImageModelSummary struct {
	Model              string   `json:"model"`
	Sizes              []string `json:"sizes,omitempty"`
	Qualities          []string `json:"qualities,omitempty"`
	MaxReferenceImages int      `json:"max_reference_images"`
}

type VideoModelSummary struct {
	Model          string   `json:"model"`
	AspectRatios   []string `json:"aspect_ratios,omitempty"`
	Resolutions    []string `json:"resolutions,omitempty"`
	MinSeconds     int      `json:"min_seconds,omitempty"`
	MaxSeconds     int      `json:"max_seconds,omitempty"`
	ParameterNotes string   `json:"parameter_notes,omitempty"`
	Description    string   `json:"description,omitempty"`
}

func ListAvailableImageModels(ctx context.Context, apiBaseURL, apiKey string) ([]ImageModelSummary, error) {
	keyModels, err := api6606.ListModels(ctx, apiBaseURL, apiKey)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]struct{}, len(keyModels))
	for _, m := range keyModels {
		allowed[strings.ToLower(m)] = struct{}{}
	}
	specs, _ := api6606.FetchImageSpecs(ctx, apiBaseURL)
	seen := make(map[string]struct{})
	out := make([]ImageModelSummary, 0)
	for _, sp := range specs {
		if !sp.Available {
			continue
		}
		low := strings.ToLower(sp.Model)
		if _, ok := allowed[low]; !ok {
			continue
		}
		seen[low] = struct{}{}
		out = append(out, ImageModelSummary{
			Model:              sp.Model,
			Sizes:              sp.Parameters.Size.Values,
			Qualities:          sp.Parameters.Quality.Values,
			MaxReferenceImages: sp.References.Images.MaxCount,
		})
	}
	// 补录该生图分组中尚未写入 specs 但名称明确属于生图的模型
	for _, m := range keyModels {
		low := strings.ToLower(m)
		if _, ok := seen[low]; ok {
			continue
		}
		if strings.Contains(low, "image") || strings.Contains(low, "flux") || strings.Contains(low, "dall-e") || strings.Contains(low, "imagen") {
			out = append(out, ImageModelSummary{Model: m})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("当前生图分组密钥未匹配到可用生图模型，请确认是否选对了生图分组")
	}
	return out, nil
}

func ListAvailableVideoModels(ctx context.Context, apiBaseURL, apiKey string) ([]VideoModelSummary, error) {
	keyModels, err := api6606.ListModels(ctx, apiBaseURL, apiKey)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]struct{}, len(keyModels))
	for _, m := range keyModels {
		allowed[strings.ToLower(m)] = struct{}{}
	}
	specs, _ := api6606.FetchVideoSpecs(ctx, apiBaseURL)
	seen := make(map[string]struct{})
	out := make([]VideoModelSummary, 0)
	for _, sp := range specs {
		if !sp.Available {
			continue
		}
		low := strings.ToLower(sp.Model)
		if _, ok := allowed[low]; !ok {
			continue
		}
		seen[low] = struct{}{}
		out = append(out, VideoModelSummary{
			Model:          sp.Model,
			AspectRatios:   sp.Parameters.AspectRatio.Values,
			Resolutions:    sp.Parameters.Resolution.Values,
			MinSeconds:     sp.Parameters.Seconds.Min,
			MaxSeconds:     sp.Parameters.Seconds.Max,
			ParameterNotes: sp.ParameterNotes,
			Description:    sp.ChannelDescription,
		})
	}
	for _, m := range keyModels {
		low := strings.ToLower(m)
		if _, ok := seen[low]; ok {
			continue
		}
		if strings.Contains(low, "video") || strings.Contains(low, "seedance") || strings.Contains(low, "kling") ||
			strings.Contains(low, "wan") || strings.Contains(low, "veo") || strings.Contains(low, "sora") ||
			strings.Contains(low, "minimax-h") || strings.Contains(low, "vidu") || strings.Contains(low, "magi") {
			out = append(out, VideoModelSummary{Model: m})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("当前视频分组密钥未匹配到可用视频模型，请确认是否选对了视频分组")
	}
	return out, nil
}

func containsIgnoreCase(list []string, target string) bool {
	for _, v := range list {
		if strings.EqualFold(v, target) {
			return true
		}
	}
	return false
}

func errObj(msg string) map[string]any {
	return map[string]any{"error": msg}
}
