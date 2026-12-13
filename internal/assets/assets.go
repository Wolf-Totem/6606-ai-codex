package assets

import (
	"embed"
	"errors"
	"path"
	"runtime"
)

//go:embed bin/*
var binFS embed.FS

func EmbeddedAuthBinary() ([]byte, error) {
	name := "cwj-auth"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	data, err := binFS.ReadFile(path.Join("bin", name))
	if err != nil || len(data) < 1024 {
		return nil, errors.New("未找到内嵌的 cwj-auth 组件，请使用打包脚本完整编译")
	}
	return data, nil
}

func EmbeddedMCPBinary() ([]byte, error) {
	name := "cwj-media-mcp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	data, err := binFS.ReadFile(path.Join("bin", name))
	if err != nil || len(data) < 1024 {
		return nil, errors.New("未找到内嵌的 cwj-media-mcp 组件，请使用打包脚本完整编译")
	}
	return data, nil
}
