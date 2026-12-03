// 本文件实现 YooAsset 2.0.0 二进制清单解析与本地资源包路径定位，读取热更与内置资源索引
// 路径解析优先命中热更缓存目录 CacheFiles，缺失时再回退至 StreamingAssets
//
// This file implements YooAsset 2.0.0 binary manifest parsing and local bundle file resolution for hotfix and built-in resource indexes
// Bundle lookup checks the hotfix CacheFiles directory first and falls back to StreamingAssets
package unityfs

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// YooManifest 表示解析后的 YooAsset 2.0.0 二进制包清单
//
// YooManifest represents a parsed YooAsset 2.0.0 binary package manifest
type YooManifest struct {
	FileVersion       string
	EnableAddressable bool
	LocationToLower   bool
	IncludeAssetGUID  bool
	OutputNameStyle   int32
	BuildPipeline     string
	PackageName       string
	PackageVersion    string
	Assets            []YooAssetEntry
	Bundles           []YooBundleEntry
}

// YooAssetEntry 描述清单中的单个逻辑资源条目及其所属 Bundle 索引
//
// YooAssetEntry describes a single logical asset entry and its owning bundle index
type YooAssetEntry struct {
	Address   string
	AssetPath string
	AssetGUID string
	Tags      []string
	BundleID  int32
}

// YooBundleEntry 描述清单中的单个物理 AssetBundle 元数据
//
// YooBundleEntry describes metadata for a single physical AssetBundle in the manifest
type YooBundleEntry struct {
	BundleName string
	UnityCRC   uint32
	FileHash   string
	FileCRC    string
	FileSize   int64
	Encrypted  bool
	Tags       []string
	DependIDs  []int32
}

type leReader struct {
	data []byte
	off  int
}

func (r *leReader) need(n int) error {
	if r.off+n > len(r.data) {
		return fmt.Errorf("unexpected EOF at offset %d (need %d, len %d)", r.off, n, len(r.data))
	}
	return nil
}

func (r *leReader) u8() (byte, error) {
	if err := r.need(1); err != nil {
		return 0, err
	}
	v := r.data[r.off]
	r.off++
	return v, nil
}

func (r *leReader) u16() (uint16, error) {
	if err := r.need(2); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint16(r.data[r.off:])
	r.off += 2
	return v, nil
}

func (r *leReader) u32() (uint32, error) {
	if err := r.need(4); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint32(r.data[r.off:])
	r.off += 4
	return v, nil
}

func (r *leReader) i32() (int32, error) {
	v, err := r.u32()
	return int32(v), err
}

func (r *leReader) i64() (int64, error) {
	if err := r.need(8); err != nil {
		return 0, err
	}
	v := int64(binary.LittleEndian.Uint64(r.data[r.off:]))
	r.off += 8
	return v, nil
}

func (r *leReader) str() (string, error) {
	n, err := r.u16()
	if err != nil {
		return "", err
	}
	if err := r.need(int(n)); err != nil {
		return "", err
	}
	s := string(r.data[r.off : r.off+int(n)])
	r.off += int(n)
	return s, nil
}

func (r *leReader) strArray() ([]string, error) {
	n, err := r.u16()
	if err != nil {
		return nil, err
	}
	res := make([]string, n)
	for i := range res {
		s, err := r.str()
		if err != nil {
			return nil, err
		}
		res[i] = s
	}
	return res, nil
}

func (r *leReader) i32Array() ([]int32, error) {
	n, err := r.u16()
	if err != nil {
		return nil, err
	}
	res := make([]int32, n)
	for i := range res {
		v, err := r.i32()
		if err != nil {
			return nil, err
		}
		res[i] = v
	}
	return res, nil
}

// ParseYooManifest 读取并解析 YooAsset 2.0.0 二进制清单文件
// 若文件头魔数不是 OOY\x00 或字段越界，则返回对应解析错误
//
// ParseYooManifest reads and decodes a YooAsset 2.0.0 binary manifest file
// It returns an error when the magic header is not OOY\x00 or when the buffer ends unexpectedly
func ParseYooManifest(path string) (*YooManifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) < 4 || string(raw[:4]) != "OOY\x00" {
		return nil, fmt.Errorf("invalid YooAsset manifest magic: %x", raw[:min(4, len(raw))])
	}
	r := &leReader{data: raw, off: 4}
	m := &YooManifest{}

	if m.FileVersion, err = r.str(); err != nil {
		return nil, err
	}
	ea, err := r.u8()
	if err != nil {
		return nil, err
	}
	ltl, err := r.u8()
	if err != nil {
		return nil, err
	}
	ig, err := r.u8()
	if err != nil {
		return nil, err
	}
	m.EnableAddressable = ea != 0
	m.LocationToLower = ltl != 0
	m.IncludeAssetGUID = ig != 0

	if m.OutputNameStyle, err = r.i32(); err != nil {
		return nil, err
	}
	if m.BuildPipeline, err = r.str(); err != nil {
		return nil, err
	}
	if m.PackageName, err = r.str(); err != nil {
		return nil, err
	}
	if m.PackageVersion, err = r.str(); err != nil {
		return nil, err
	}

	assetCount, err := r.i32()
	if err != nil {
		return nil, err
	}
	m.Assets = make([]YooAssetEntry, assetCount)
	for i := 0; i < int(assetCount); i++ {
		var e YooAssetEntry
		if e.Address, err = r.str(); err != nil {
			return nil, err
		}
		if e.AssetPath, err = r.str(); err != nil {
			return nil, err
		}
		if e.AssetGUID, err = r.str(); err != nil {
			return nil, err
		}
		if e.Tags, err = r.strArray(); err != nil {
			return nil, err
		}
		if e.BundleID, err = r.i32(); err != nil {
			return nil, err
		}
		m.Assets[i] = e
	}

	bundleCount, err := r.i32()
	if err != nil {
		return nil, err
	}
	m.Bundles = make([]YooBundleEntry, bundleCount)
	for i := 0; i < int(bundleCount); i++ {
		var b YooBundleEntry
		if b.BundleName, err = r.str(); err != nil {
			return nil, err
		}
		if b.UnityCRC, err = r.u32(); err != nil {
			return nil, err
		}
		if b.FileHash, err = r.str(); err != nil {
			return nil, err
		}
		if b.FileCRC, err = r.str(); err != nil {
			return nil, err
		}
		if b.FileSize, err = r.i64(); err != nil {
			return nil, err
		}
		enc, err := r.u8()
		if err != nil {
			return nil, err
		}
		b.Encrypted = enc != 0
		if b.Tags, err = r.strArray(); err != nil {
			return nil, err
		}
		if b.DependIDs, err = r.i32Array(); err != nil {
			return nil, err
		}
		m.Bundles[i] = b
	}

	return m, nil
}

// FindLatestManifest 在客户端目录中定位最新的 PackageManifest_DefaultPackage_*.bytes 文件
// 函数会先检查热更目录 launcher_Data/yoo/DefaultPackage/ManifestFiles，不存在时回退到 StreamingAssets
//
// FindLatestManifest locates the newest PackageManifest_DefaultPackage_*.bytes under a client directory
// It checks the hotfix directory launcher_Data/yoo/DefaultPackage/ManifestFiles first and falls back to StreamingAssets
func FindLatestManifest(clientDir string) (string, error) {
	dataDir := filepath.Join(clientDir, "launcher_Data")
	cacheManifestDir := filepath.Join(dataDir, "yoo", "DefaultPackage", "ManifestFiles")
	verPath := filepath.Join(cacheManifestDir, "PackageManifest_DefaultPackage.version")
	if verBytes, err := os.ReadFile(verPath); err == nil {
		ver := strings.TrimSpace(string(verBytes))
		candidate := filepath.Join(cacheManifestDir, "PackageManifest_DefaultPackage_"+ver+".bytes")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}

	saDir := filepath.Join(dataDir, "StreamingAssets", "yoo", "DefaultPackage")
	verPath = filepath.Join(saDir, "PackageManifest_DefaultPackage.version")
	verBytes, err := os.ReadFile(verPath)
	if err != nil {
		return "", fmt.Errorf("cannot locate PackageManifest version file under %s: %w", clientDir, err)
	}
	ver := strings.TrimSpace(string(verBytes))
	candidate := filepath.Join(saDir, "PackageManifest_DefaultPackage_"+ver+".bytes")
	if _, err := os.Stat(candidate); err != nil {
		return "", fmt.Errorf("manifest file not found: %s", candidate)
	}
	return candidate, nil
}

// ResolveBundleFile 根据清单条目的哈希定位实际磁盘文件，优先返回热更缓存中的 __data 文件
//
// ResolveBundleFile locates the on-disk file for a bundle entry, preferring the hotfix CacheFiles __data file
func ResolveBundleFile(clientDir string, b YooBundleEntry) (string, error) {
	dataDir := filepath.Join(clientDir, "launcher_Data")
	if len(b.FileHash) >= 2 {
		cacheFile := filepath.Join(dataDir, "yoo", "DefaultPackage", "CacheFiles", b.FileHash[:2], b.FileHash, "__data")
		if _, err := os.Stat(cacheFile); err == nil {
			return cacheFile, nil
		}
	}
	saFile := filepath.Join(dataDir, "StreamingAssets", "yoo", "DefaultPackage", b.FileHash+".bundle")
	if _, err := os.Stat(saFile); err == nil {
		return saFile, nil
	}
	return "", fmt.Errorf("bundle file not found for %s (hash=%s)", b.BundleName, b.FileHash)
}
