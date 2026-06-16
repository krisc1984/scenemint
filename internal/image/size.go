package image

import "strings"

const defaultSize = "1:1"

var allowedSizes = []string{"1:1", "16:9", "9:16"}

// ratioPixels 把前端使用的比例映射为 Agnes 要求的像素尺寸。
var ratioPixels = map[string]string{
	"1:1":  "1024x1024",
	"16:9": "1280x720",
	"9:16": "720x1280",
}

func normalize(req GenerateRequest) GenerateRequest {
	req.Size = normalizeSize(req.Size)
	return req
}

func normalizeSize(size string) string {
	size = strings.TrimSpace(size)
	for _, allowed := range allowedSizes {
		if size == allowed {
			return size
		}
	}
	return defaultSize
}

// pixelSizeOf 把归一化后的比例转换为上游 Agnes 要求的像素尺寸字符串。
// 未知比例回退到正方形像素尺寸。
func pixelSizeOf(ratio string) string {
	if pixel, ok := ratioPixels[ratio]; ok {
		return pixel
	}
	return ratioPixels[defaultSize]
}
