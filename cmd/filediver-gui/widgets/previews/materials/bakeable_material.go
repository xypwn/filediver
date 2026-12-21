package materials

import (
	"errors"
	"io/fs"
	"strings"

	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	"github.com/xypwn/filediver/stingray"
)

type bakeFS struct {
	fs.FS
}

func (bfs *bakeFS) Open(name string) (fs.File, error) {
	switch name {
	case "shaders/lighting.frag":
		return bfs.FS.Open("shaders/bake.frag")
	case "shaders/object.vert":
		return bfs.FS.Open("shaders/bake.vert")
	default:
		return bfs.FS.Open(name)
	}
}

func (bfs *bakeFS) ReadFile(name string) ([]byte, error) {
	file, err := bfs.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	result := make([]byte, info.Size())

	_, err = file.Read(result)
	if err != nil {
		return nil, err
	}
	return result, nil
}

type BakeableMaterial struct {
	*BaseMaterial
}

func (mat *BakeableMaterial) Generate() error {
	return errors.ErrUnsupported
}

func (mat *BakeableMaterial) compile(shaderPaths []string) (err error) {
	mat.program, err = glutils.CreateProgramFromSources(
		&bakeFS{FS: unitPreviewShaderCode},
		shaderPaths...,
	)
	return
}

func (mat *BakeableMaterial) buildAndCache(shaderPaths []string) error {
	if shaderCache == nil {
		shaderCache = make(map[string]shaderCacheEntry)
	}
	mat.shaderCacheKey = strings.Join(shaderPaths, "&&") + "&&bake"
	var entry shaderCacheEntry
	var contains bool
	if entry, contains = shaderCache[mat.shaderCacheKey]; contains {
		mat.program = entry.program
	} else {
		err := mat.compile(shaderPaths)
		if err != nil {
			return err
		}
		entry.program = mat.program
	}
	entry.users += 1
	shaderCache[mat.shaderCacheKey] = entry
	return nil
}

func (mat *BakeableMaterial) generate(shaderPaths []string, textures int, _ []string) error {
	if mat.isGenerated() {
		// already generated this material
		return nil
	}
	if err := mat.buildAndCache(shaderPaths); err != nil {
		return err
	}

	mat.textures = make([]Texture, textures)
	mat.uniforms.generate(mat.program)
	mat.createUniformBlocks()
	return nil
}

func (mat *BakeableMaterial) Bakeable() bool {
	return true
}

func (mat *BakeableMaterial) UseBakeable() bool {
	return mat.Use()
}

func NewBakeableMaterial(id stingray.FileID, name string, shown bool) Material {
	return &BakeableMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

// sanity check
var _ Material = &BakeableMaterial{}
