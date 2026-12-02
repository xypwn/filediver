package app

import (
	"encoding"
	"encoding/binary"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"hash/fnv"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"time"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

const cacheKeyFilename = "cache_key.json"
const cacheDataFilename = "cache_data.gob"

// Cache key: If one of these is out of date,
// the cache is considered out of date.
type CacheKey struct {
	// Additional version field; increment in case something breaks
	MajorVersion uint64
	// Hash for CacheData structure.
	CacheDataStructHash uint64
	// All files in data and data/game with their mod times
	DataFileModTimes map[string]time.Time
}

type CacheData struct {
	Valid              bool
	Metadata           map[stingray.FileID]FileMetadata
	DataDir            *stingray.DataDir
	SkinOverrideGroups []datalib.UnitSkinOverrideGroup
}

// Recursively calculated from CacheData fields
var CacheDataStructHash uint64

func init() {
	CacheDataStructHash = structHash[CacheData]()
}

func structHash[T any]() uint64 {
	// Some interfaces that may mess up how this hash works.
	// If we do end up needing these, we might add exceptions
	// and use CacheKey.MajorVersion.
	forbiddenInterfaces := []reflect.Type{
		reflect.TypeFor[gob.GobEncoder](),
		reflect.TypeFor[gob.GobDecoder](),
		reflect.TypeFor[encoding.BinaryMarshaler](),
		reflect.TypeFor[encoding.BinaryUnmarshaler](),
	}

	var writeBin func(h hash.Hash64, v any)
	writeBin = func(h hash.Hash64, v any) {
		// Convert non-fixed-sized to fixed-sized.
		switch val := v.(type) {
		case uint:
			v = uint64(val)
		case int:
			v = int64(val)
		}

		if err := binary.Write(h, binary.LittleEndian, v); err != nil {
			// Writing to Hash64 should never err. If anything, this
			// is a programmer error.
			panic(err)
		}
	}

	var writeType func(h hash.Hash64, t reflect.Type)
	writeType = func(h hash.Hash64, t reflect.Type) {
		// The rule of thumb here is that we write binary data to the hash in a
		// way where we could theoretically decode that binary data back to
		// the type structure.

		writeBin(h, uint(t.Kind()))
		switch t.Kind() {
		case reflect.Bool, reflect.String,
			reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
			reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128:
			// Kind() already covers this.
		case reflect.Array:
			writeBin(h, t.Len())
			writeType(h, t.Elem())
		case reflect.Slice:
			writeType(h, t.Elem())
		case reflect.Map:
			writeType(h, t.Key())
			writeType(h, t.Elem())
		case reflect.Pointer:
			writeType(h, t.Elem())
		case reflect.Struct:
			writeBin(h, t.NumField())
			for i := range t.NumField() {
				f := t.Field(i)
				writeBin(h, len(f.Name))
				h.Write([]byte(f.Name))
				writeBin(h, len(f.PkgPath))
				h.Write([]byte(f.PkgPath))
				writeBin(h, len(f.Tag))
				h.Write([]byte(f.Tag))
				writeBin(h, f.Anonymous)
				writeType(h, f.Type)
			}

			for _, iface := range forbiddenInterfaces {
				if t.Implements(iface) {
					panic(fmt.Sprintf("struct %s implements forbidden interface %s", t.String(), iface.String()))
				}
			}
		default:
			panic(fmt.Sprintf("unsupported data type %s", t.String()))
		}
	}
	h := fnv.New64a()
	writeType(h, reflect.TypeFor[T]())
	return h.Sum64()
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
//
// validKey is always the currently valid key.
func readCache(gameDir, cacheDir string) (validKey CacheKey, cacheData CacheData, err error) {
	cacheOk := true

	cacheKeyPath := filepath.Join(cacheDir, cacheKeyFilename)
	cacheDataPath := filepath.Join(cacheDir, cacheDataFilename)

	modTimes, err := getDataFileModTimes(gameDir)
	if err != nil {
		return CacheKey{}, CacheData{}, err
	}
	validKey = CacheKey{
		MajorVersion:        0,
		CacheDataStructHash: CacheDataStructHash,
		DataFileModTimes:    modTimes,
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
		if savedKey.MajorVersion != validKey.MajorVersion ||
			savedKey.CacheDataStructHash != validKey.CacheDataStructHash ||
			!maps.Equal(savedKey.DataFileModTimes, validKey.DataFileModTimes) {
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

	return validKey, cacheData, nil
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
