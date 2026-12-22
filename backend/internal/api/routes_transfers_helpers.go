package api

import (
	"mime"
	"path/filepath"
	"strings"
)

func inferMimeType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".pdf":
		return "application/pdf"
	case ".txt", ".md", ".csv":
		return "text/plain; charset=utf-8"
	case ".zip":
		return "application/zip"
	}
	if detected := mime.TypeByExtension(ext); detected != "" {
		return detected
	}
	return "application/octet-stream"
}

func inferCategory(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".heic":
		return "photo"
	case ".mp4", ".mkv", ".mov", ".webm", ".avi":
		return "video"
	case ".pdf", ".doc", ".docx", ".txt", ".md", ".csv":
		return "doc"
	case ".zip", ".7z", ".rar", ".tar", ".gz":
		return "archive"
	case ".mp3", ".flac", ".aac", ".wav", ".ogg":
		return "audio"
	default:
		return "other"
	}
}
