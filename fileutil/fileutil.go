package fileutil

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"hash/fnv"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/mholt/archives"
	"github.com/xypwn/filediver/util"
)

func Download(ctx util.ProgressContext, dest, url string, perms int, progressStatus bool) error {
	ctx.SetProgress(-1, "fetching")
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	f, err := os.OpenFile(dest, os.O_RDWR|os.O_CREATE|os.O_TRUNC, os.FileMode(perms))
	if err != nil {
		return err
	}
	defer f.Close()
	defer func() {
		if err != nil {
			os.Remove(dest)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("get %v: %v", url, resp.Status)
	}

	ctx.SetProgress(0, "downloading")
	currentBytes := 0
	var buf [65536]byte
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		n, err := resp.Body.Read(buf[:])
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		_, err = f.Write(buf[:n])
		if err != nil {
			return err
		}

		if resp.ContentLength > 0 {
			statusSfx := ""
			if progressStatus {
				const mebi = 1 << 20
				statusSfx = fmt.Sprintf(" (%.1f/%.1f MiB)", float64(currentBytes)/mebi, float64(resp.ContentLength)/mebi)
			}
			ctx.SetProgress(float64(currentBytes)/float64(resp.ContentLength), "downloading"+statusSfx)
		}
		currentBytes += n
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return nil
}

func Unarchive(ctx util.ProgressContext, arPath string, dest string, stripFirstDir bool) (files []string, err error) {
	ctx.SetProgress(-1, "extracting")

	var arEx archives.Extractor
	{
		var ok bool
		arFormat, _, err := archives.Identify(ctx, arPath, nil)
		if err != nil {
			return nil, err
		}
		arEx, ok = arFormat.(archives.Extractor)
		if !ok {
			return nil, errors.New("unable to extract archive")
		}
	}

	var extractedFileNames []string
	arR, err := os.Open(arPath)
	if err != nil {
		return nil, err
	}
	defer arR.Close()

	if err := arEx.Extract(ctx, arR, func(ctxCtx context.Context, fInfo archives.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		if !fInfo.Mode().IsRegular() {
			return nil
		}
		f, err := fInfo.Open()
		if err != nil {
			return err
		}
		defer f.Close()
		nameInArchive := filepath.Clean(fInfo.NameInArchive)
		if stripFirstDir {
			i := strings.IndexAny(nameInArchive, "/\\")
			if i != -1 {
				nameInArchive = nameInArchive[i+1:]
			}
		}
		path := filepath.Clean(filepath.Join(dest, nameInArchive))
		if !strings.HasPrefix(path, dest) {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
			return err
		}
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fInfo.Mode())
		if err != nil {
			return err
		}
		defer out.Close()
		if _, err := io.Copy(out, f); err != nil {
			return err
		}
		extractedFileNames = append(extractedFileNames, nameInArchive)
		return nil
	}); err != nil {
		return nil, err
	}
	return extractedFileNames, nil
}

type VisitFunc func(path string, info fs.FileInfo) (bool, error)

func DirHash(dir string, visit VisitFunc) (uint64, error) {
	hashWriteFile := func(h hash.Hash, path, relPath string) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		if err := binary.Write(h, binary.LittleEndian, int64(len(relPath))); err != nil {
			return err
		}
		h.Write([]byte(relPath))

		info, err := f.Stat()
		if err != nil {
			return err
		}

		if err := binary.Write(h, binary.LittleEndian, uint32(info.Mode())); err != nil {
			return err
		}

		if err := binary.Write(h, binary.LittleEndian, info.Size()); err != nil {
			return err
		}
		_, err = io.Copy(h, f)
		return err
	}

	if visit == nil {
		visit = func(path string, info fs.FileInfo) (bool, error) { return true, nil }
	}
	hash := fnv.New64a()
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		relPath, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		shouldVisit, err := visit(relPath, info)
		if err != nil {
			if err == filepath.SkipAll || err == filepath.SkipDir {
				return fmt.Errorf("%w (wrapped by DirHash)", err)
			}
			return err
		}
		if !shouldVisit {
			if info.IsDir() {
				return filepath.SkipDir
			} else {
				return nil
			}
		}
		if !info.IsDir() {
			if err := hashWriteFile(hash, path, relPath); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return 0, err
	}
	return hash.Sum64(), nil
}
