package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Digest 返回已校验配置 canonical JSON 编码上的稳定 SHA256：struct 字段
// 顺序加上排序后的 map key 使字节确定性（PRD §9.1）。只有读取整个配置的
// 阶段依赖完整 digest；更细的阶段 key 在 engine 中派生。
func (c *Config) Digest() (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", ob.Wrapf(err, "canonical config json")
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}
