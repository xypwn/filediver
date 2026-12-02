package app

import (
	"encoding/gob"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"time"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

const cacheKeyFilename = "cache_key.json"
const cacheDataFilename = "cache_data.gob"

// Cache key: If one of these is out of date,
// the cache is considered out of date.
type CacheKey struct {
	// Filediver version string
	FilediverVersion string
	// All files in data and data/game with their mod times
	DataFileModTimes map[string]time.Time
}

type CacheData struct {
	Valid              bool
	Metadata           map[stingray.FileID]FileMetadata
	DataDir            *stingray.DataDir
	SkinOverrideGroups []datalib.UnitSkinOverrideGroup
}

func getDataFileModTimes(gameDir string) (map[string]time.Time, error) {
	res := make(map[string]time.Time)
	collect := func(dir, namePfx string) error {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, ent := range ents {
			if !ent.Type().IsRegular() {
				continue
			}
			info, err := ent.Info()
			if err != nil {
				return err
			}
			res[namePfx+ent.Name()] = info.ModTime()
		}
		return nil
	}
	if err := collect(filepath.Join(gameDir, "data"), "data/"); err != nil {
		return nil, err
	}
	if err := collect(filepath.Join(gameDir, "data", "game"), "data/game/"); err != nil {
		return nil, err
	}
	return res, nil
}

// cacheData.Valid indicates whether the cacheData is actually usable.
// NOTE: This does silently drop some errors associated with reading cache files,
// simply counting them as an invalid cache.
func readCache(gameDir, cacheDir, cacheFilediverVersion string) (cacheKey CacheKey, cacheData CacheData, err error) {
	cacheOk := true

	cacheKeyPath := filepath.Join(cacheDir, cacheKeyFilename)
	cacheDataPath := filepath.Join(cacheDir, cacheDataFilename)

	modTimes, err := getDataFileModTimes(gameDir)
	if err != nil {
		return CacheKey{}, CacheData{}, err
	}
	cacheKey = CacheKey{
		FilediverVersion: cacheFilediverVersion,
		DataFileModTimes: modTimes,
	}

	if err := os.MkdirAll(cacheDir, os.ModePerm); err != nil {
		return CacheKey{}, CacheData{}, err
	}

	readCacheKey := func() (CacheKey, error) {
		f, err := os.Open(cacheKeyPath)
		if err != nil {
			return CacheKey{}, err
		}
		defer f.Close()
		var key CacheKey
		if err := json.NewDecoder(f).Decode(&key); err != nil {
			return CacheKey{}, err
		}
		return key, nil
	}
	readCacheData := func() (CacheData, error) {
		f, err := os.Open(cacheDataPath)
		if err != nil {
			return CacheData{}, err
		}
		defer f.Close()
		var data CacheData
		if err := gob.NewDecoder(f).Decode(&data); err != nil {
			return CacheData{}, err
		}
		return data, nil
	}

	savedKey, err := readCacheKey()
	if err != nil {
		// on reading/decoding error,
		// just overwrite the cache (includes
		// FileNotFound)
		cacheOk = false
	}
	if cacheOk {
		if savedKey.FilediverVersion != cacheKey.FilediverVersion ||
			!maps.Equal(savedKey.DataFileModTimes, cacheKey.DataFileModTimes) {
			cacheOk = false
		}
	}
	if cacheOk {
		data, err := readCacheData()
		if err == nil {
			cacheData = data
			if !data.Valid {
				cacheOk = false
			}
		} else {
			// on reading/decoding error,
			// just overwrite the cache (includes
			// FileNotFound)
			cacheOk = false
		}
	}
	cacheData.Valid = cacheOk

	return cacheKey, cacheData, nil
}

func writeCache(cacheDir string, cacheKey CacheKey, cacheData CacheData) error {
	cacheKeyPathTmp := filepath.Join(cacheDir, ".tmp."+cacheKeyFilename)
	cacheKeyPath := filepath.Join(cacheDir, cacheKeyFilename)
	cacheDataPath := filepath.Join(cacheDir, cacheDataFilename)

	// First, let the FS know that the old cache is invalid.
	if err := os.Remove(cacheKeyPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	writeCacheData := func(data CacheData) error {
		f, err := os.Create(cacheDataPath)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := gob.NewEncoder(f).Encode(data); err != nil {
			return err
		}
		return nil
	}
	writeCacheKeyTmp := func(key CacheKey) error {
		f, err := os.Create(cacheKeyPathTmp)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := json.NewEncoder(f).Encode(key); err != nil {
			return err
		}
		return nil
	}
	if err := writeCacheData(cacheData); err != nil {
		return err
	}
	if err := writeCacheKeyTmp(cacheKey); err != nil {
		return err
	}
	// Committing the cache key should be the last
	// step to (somewhat) guarantee atomicity.
	return os.Rename(cacheKeyPathTmp, cacheKeyPath)
}
