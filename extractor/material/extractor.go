package material

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/extractor/entity"
	extr_texture "github.com/xypwn/filediver/extractor/texture"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
	d3dops "github.com/xypwn/filediver/stingray/unit/material/d3d/opcodes"
)

type ImageOptions struct {
	Jpeg           bool                 // PNG if false, JPEG if true
	JpegQuality    int                  // Quality if Jpeg == true; interval = [1;100]; 0 for default quality
	PngCompression png.CompressionLevel // Compression if Jpeg == false
	Raw            bool                 // Save raw dds in addition to png/jpg using gltf MSFT DDS extension if true
}

// Adds back in the truncated Z component of a normal map.
func postProcessReconstructNormalZ(img image.Image) (image.Image, error) {
	calcZ := func(x, y float64) float64 {
		return math.Sqrt(-x*x - y*y + 1)
	}
	switch img := img.(type) {
	case *image.NRGBA:
		for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
			for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
				idx := img.PixOffset(iX, iY)
				r, g := img.Pix[idx], img.Pix[idx+1]
				x, y := (float64(r)/127.5)-1, (float64(g)/127.5)-1
				z := calcZ(x, y)
				img.Pix[idx+2] = uint8(math.Round((z + 1) * 127.5))
			}
		}
		return img, nil
	default:
		return nil, errors.New("postProcessReconstructNormalZ: unsupported image type")
	}
}

// Adds back in the truncated Z component of a normal map and flips Y component.
func postProcessReconstructNormalZFlipY(img image.Image) (image.Image, error) {
	calcZ := func(x, y float64) float64 {
		return math.Sqrt(-x*x - y*y + 1)
	}
	switch img := img.(type) {
	case *image.NRGBA:
		for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
			for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
				idx := img.PixOffset(iX, iY)
				r, g := img.Pix[idx], img.Pix[idx+1]
				x, y := (float64(r)/127.5)-1, (float64(g)/127.5)-1
				z := calcZ(x, y)
				img.Pix[idx+1] = 255 - g
				img.Pix[idx+2] = uint8(math.Round((z + 1) * 127.5))
			}
		}
		return img, nil
	default:
		return nil, errors.New("postProcessReconstructNormalZ: unsupported image type")
	}
}

// Flips Y component of normal map.
func postProcessNormalFlipY(img image.Image) (image.Image, error) {
	switch img := img.(type) {
	case *image.NRGBA:
		for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
			for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
				idx := img.PixOffset(iX, iY)
				img.Pix[idx+1] = 255 - img.Pix[idx+1]
			}
		}
		return img, nil
	default:
		return nil, errors.New("postProcessReconstructNormalZ: unsupported image type")
	}
}

// Creates a metallic roughness texture with the metallic channel set to 0.
// The roughness value is sourced from the blue channel
func postProcessTexNormalsToRoughness(img image.Image) (image.Image, error) {
	switch img := img.(type) {
	case *image.NRGBA:
		for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
			for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
				idx := img.PixOffset(iX, iY)
				img.Pix[idx] = 0
				img.Pix[idx+1] = img.Pix[idx+2]
				img.Pix[idx+2] = 0
				img.Pix[idx+3] = 255
			}
		}
		return img, nil
	default:
		return nil, errors.New("postProcessNARToRoughness: unsupported image type")
	}
}

// Attempts to completely remove the influence of the alpha channel,
// giving the whole image an opacity of 1.
func postProcessToOpaque(img image.Image) (image.Image, error) {
	switch img := img.(type) {
	case *image.NRGBA:
		for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
			for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
				idx := img.PixOffset(iX, iY)
				img.Pix[idx+3] = 255
			}
		}
		return img, nil
	default:
		return nil, errors.New("postProcessToOpaque: unsupported image type")
	}
}

func isAlphaClip(ctx *extractor.Context, id stingray.Hash) (bool, error) {
	ddsData, err := extr_texture.ExtractDDSData(ctx, stingray.NewFileID(id, stingray.Sum("texture")))
	if err != nil {
		return false, err
	}
	tex, err := dds.Decode(bytes.NewReader(ddsData), false)
	if err != nil {
		return false, err
	}

	if len(tex.Images) > 1 {
		tex = dds.StackLayers(tex)
	}
	switch img := tex.Image.(type) {
	case *image.NRGBA:
		for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
			for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
				idx := img.PixOffset(iX, iY)
				if img.Pix[idx+3] > 0 && img.Pix[idx+3] != 255 {
					return false, nil
				}
			}
		}
		return true, nil
	default:
		return false, errors.New("postProcessToOpaque: unsupported image type")
	}
}

func isAlphaOpaque(ctx *extractor.Context, id stingray.Hash) (bool, error) {
	ddsData, err := extr_texture.ExtractDDSData(ctx, stingray.NewFileID(id, stingray.Sum("texture")))
	if err != nil {
		return false, err
	}
	tex, err := dds.Decode(bytes.NewReader(ddsData), false)
	if err != nil {
		return false, err
	}

	if len(tex.Images) > 1 {
		tex = dds.StackLayers(tex)
	}
	switch img := tex.Image.(type) {
	case *image.NRGBA:
		for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
			for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
				idx := img.PixOffset(iX, iY)
				if img.Pix[idx+3] != 255 {
					return false, nil
				}
			}
		}
		return true, nil
	default:
		return false, errors.New("postProcessToOpaque: unsupported image type")
	}
}

// Returns a function that uses a specific channel of an emissive map and an emissive color to create
// a gltf emissive map
func createPostProcessOpacityClip(ctx *extractor.Context, opacityClipHash stingray.Hash) (func(image.Image) (image.Image, error), error) {
	opacityClip, err := loadImage(ctx, opacityClipHash)
	if err != nil {
		return nil, err
	}

	opacityClipImage, nrgbaOk := opacityClip.(*image.NRGBA)
	opacityClipImageGray, grayOk := opacityClip.(*image.Gray)

	if !nrgbaOk && !grayOk {
		return nil, fmt.Errorf("failed to convert opacity clip image to either gray or nrgba")
	}

	return func(inImg image.Image) (image.Image, error) {
		var opcBounds image.Rectangle
		var outImg *image.NRGBA
		if nrgbaOk {
			opcBounds = opacityClipImage.Bounds()
		} else {
			opcBounds = opacityClipImageGray.Bounds()
		}
		inImgNRGBA, ok := inImg.(*image.NRGBA)
		if !ok {
			return nil, errors.New("postProcessOpacityClip: unsupported image type")
		}
		if opcBounds.Dx() > inImg.Bounds().Dx() || opcBounds.Dy() > inImg.Bounds().Dy() {
			outImg = image.NewNRGBA(opcBounds)
		} else {
			outImg = inImgNRGBA
		}
		imgToOpacityX := float32(opcBounds.Size().X) / float32(outImg.Bounds().Size().X)
		imgToOpacityY := float32(opcBounds.Size().Y) / float32(outImg.Bounds().Size().Y)
		outImgToInImgX := float32(inImg.Bounds().Size().X) / float32(outImg.Bounds().Size().X)
		outImgToInImgY := float32(inImg.Bounds().Size().Y) / float32(outImg.Bounds().Size().Y)

		for iY := outImg.Rect.Min.Y; iY < outImg.Rect.Max.Y; iY++ {
			for iX := outImg.Rect.Min.X; iX < outImg.Rect.Max.X; iX++ {
				idx := outImg.PixOffset(iX, iY)
				inIdx := inImgNRGBA.PixOffset(min(int(float32(iX)*outImgToInImgX), inImgNRGBA.Rect.Max.X-1), min(int(float32(iY)*outImgToInImgY), inImgNRGBA.Rect.Max.Y-1))
				outImg.Pix[idx] = inImgNRGBA.Pix[inIdx]
				outImg.Pix[idx+1] = inImgNRGBA.Pix[inIdx+1]
				outImg.Pix[idx+2] = inImgNRGBA.Pix[inIdx+2]
				if nrgbaOk {
					x, y := min(int(float32(iX)*imgToOpacityX), opacityClipImage.Rect.Max.X-1), min(int(float32(iY)*imgToOpacityY), opacityClipImage.Rect.Max.Y-1)
					opacityIdx := opacityClipImage.PixOffset(x, y)
					outImg.Pix[idx+3] = opacityClipImage.Pix[opacityIdx]
				} else {
					x, y := min(int(float32(iX)*imgToOpacityX), opacityClipImageGray.Rect.Max.X-1), min(int(float32(iY)*imgToOpacityY), opacityClipImageGray.Rect.Max.Y-1)
					opacityIdx := opacityClipImageGray.PixOffset(x, y)
					outImg.Pix[idx+3] = opacityClipImageGray.Pix[opacityIdx]
				}
			}
		}
		return outImg, nil
	}, nil
}

// Returns a function that uses a specific channel of an emissive map and an emissive color to create
// a gltf emissive map
func createPostProcessEmissiveColor(color []float32, channel int) (func(image.Image) (image.Image, error), error) {
	if len(color) < 3 {
		return nil, fmt.Errorf("createPostProcessEmissiveColor: color %v does not have enough entries", color)
	}
	return func(img image.Image) (image.Image, error) {
		switch img := img.(type) {
		case *image.NRGBA:
			for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
				for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
					idx := img.PixOffset(iX, iY)
					emissivePct := float32(img.Pix[idx+channel]) / 255.0
					img.Pix[idx] = uint8(color[0] * 255.0 * emissivePct)
					img.Pix[idx+1] = uint8(color[1] * 255.0 * emissivePct)
					img.Pix[idx+2] = uint8(color[2] * 255.0 * emissivePct)
					img.Pix[idx+3] = 255
				}
			}
			return img, nil
		case *image.Gray:
			outImg := image.NewNRGBA(img.Rect)
			return outImg, nil
		default:
			return nil, errors.New("postProcessEmissiveColor: unsupported image type")
		}
	}, nil
}

// Returns a function that sets a constant color in the rgb channel of a texture
func createPostProcessToColor(color []float32) (func(image.Image) (image.Image, error), error) {
	if len(color) < 3 {
		return nil, fmt.Errorf("createPostProcessEmissiveColor: color %v does not have enough entries", color)
	}
	return func(img image.Image) (image.Image, error) {
		switch img := img.(type) {
		case *image.NRGBA:
			for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
				for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
					idx := img.PixOffset(iX, iY)
					img.Pix[idx] = uint8(color[0] * 255.0)
					img.Pix[idx+1] = uint8(color[1] * 255.0)
					img.Pix[idx+2] = uint8(color[2] * 255.0)
				}
			}
			return img, nil
		default:
			return nil, errors.New("postProcessEmissiveColor: unsupported image type")
		}
	}, nil
}

// Returns a function that uses the red of the index_emissive and the lut_color to create an albedo texture
func createPostProcessLutColor(ctx *extractor.Context, lutColorHash stingray.Hash) (func(image.Image) (image.Image, error), error) {
	lutColorData, err := extr_texture.ExtractDDSData(ctx,
		stingray.NewFileID(lutColorHash, stingray.Sum("texture")))
	if err != nil {
		return nil, err
	}
	lutColor, err := dds.Decode(bytes.NewReader(lutColorData), false)
	if err != nil {
		return nil, err
	}
	lutColorNRGBA, ok := lutColor.Image.(*image.NRGBA)
	if !ok {
		return nil, fmt.Errorf("lutColor could not be converted to NRGBA")
	}
	return func(img image.Image) (image.Image, error) {
		switch img := img.(type) {
		case *image.NRGBA:
			for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
				for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
					idx := img.PixOffset(iX, iY)
					// index of lut stored in red channel
					colorIndex := img.Pix[idx]
					lutPixelIdx := lutColorNRGBA.PixOffset(int(colorIndex), 1)
					img.Pix[idx] = lutColorNRGBA.Pix[lutPixelIdx]
					img.Pix[idx+1] = lutColorNRGBA.Pix[lutPixelIdx+1]
					img.Pix[idx+2] = lutColorNRGBA.Pix[lutPixelIdx+2]
					img.Pix[idx+3] = 255
				}
			}
			return img, nil
		case *image.Alpha:
			outImg := image.NewNRGBA(img.Rect)
			for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
				for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
					idx := img.PixOffset(iX, iY)
					outIdx := outImg.PixOffset(iX, iY)
					colorIndex := img.Pix[idx]
					lutPixelIdx := lutColorNRGBA.PixOffset(int(colorIndex), 1)
					outImg.Pix[outIdx] = lutColorNRGBA.Pix[lutPixelIdx]
					outImg.Pix[outIdx+1] = lutColorNRGBA.Pix[lutPixelIdx+1]
					outImg.Pix[outIdx+2] = lutColorNRGBA.Pix[lutPixelIdx+2]
					outImg.Pix[outIdx+3] = 255
				}
			}
			return outImg, nil
		case *image.Gray:
			outImg := image.NewNRGBA(img.Rect)
			for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
				for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
					idx := img.PixOffset(iX, iY)
					outIdx := outImg.PixOffset(iX, iY)
					colorIndex := img.Pix[idx]
					lutPixelIdx := lutColorNRGBA.PixOffset(int(colorIndex), 1)
					outImg.Pix[outIdx] = lutColorNRGBA.Pix[lutPixelIdx]
					outImg.Pix[outIdx+1] = lutColorNRGBA.Pix[lutPixelIdx+1]
					outImg.Pix[outIdx+2] = lutColorNRGBA.Pix[lutPixelIdx+2]
					outImg.Pix[outIdx+3] = 255
				}
			}
			return outImg, nil
		default:
			return nil, fmt.Errorf("postProcessEmissiveColor: unsupported image type")
		}
	}, nil
}

// Moves the clearcoat data to the location expected by the gltf materials
func postProcessIlluminateClearcoat(img image.Image) (image.Image, error) {
	/**
	 * illuminate_data:
	 *	R - coat roughness
	 *	G - metallic
	 *	B - coat weight
	 *	A - unknown
	 */
	switch img := img.(type) {
	case *image.NRGBA:
		for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
			for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
				idx := img.PixOffset(iX, iY)
				img.Pix[idx+1] = img.Pix[idx]
				img.Pix[idx] = img.Pix[idx+2]
			}
		}
		return img, nil
	default:
		return nil, errors.New("postProcessIlluminateClearcoat: unsupported image type")
	}
}

// Moves the MRA data to the location expected by the gltf materials
func postProcessMRA(img image.Image) (image.Image, error) {
	/**
	 * mra:
	 *	R - metallic
	 *	G - roughness
	 *	B - AO
	 *	A - unknown
	 */
	switch img := img.(type) {
	case *image.NRGBA:
		for iY := img.Rect.Min.Y; iY < img.Rect.Max.Y; iY++ {
			for iX := img.Rect.Min.X; iX < img.Rect.Max.X; iX++ {
				idx := img.PixOffset(iX, iY)
				temp := img.Pix[idx+2]
				img.Pix[idx+2] = img.Pix[idx]
				img.Pix[idx] = temp
			}
		}
		return img, nil
	default:
		return nil, errors.New("postProcessIlluminateClearcoat: unsupported image type")
	}
}

func WriteDDS(ctx *extractor.Context, doc *gltf.Document, ddsR io.ReadSeeker, postProcess func(image.Image) (image.Image, error), imgOpts *ImageOptions, suffix string) (uint32, error) {
	tex, err := dds.Decode(ddsR, false)
	if err != nil {
		return 0, err
	}

	layers := len(tex.Images)
	if layers > 1 {
		tex = dds.StackLayers(tex)
	}

	if postProcess != nil {
		outImg, err := postProcess(tex.Image)
		if err != nil {
			return 0, err
		}
		tex.Image = outImg
	}
	var encData bytes.Buffer
	var mimeType string
	if imgOpts != nil && imgOpts.Jpeg {
		quality := jpeg.DefaultQuality
		if imgOpts.JpegQuality != 0 {
			quality = imgOpts.JpegQuality
		}
		if err := jpeg.Encode(&encData, tex, &jpeg.Options{Quality: quality}); err != nil {
			return 0, err
		}
		mimeType = "image/jpeg"
	} else {
		compression := png.DefaultCompression
		if imgOpts != nil {
			compression = imgOpts.PngCompression
		}
		if err := (&png.Encoder{
			CompressionLevel: compression,
		}).Encode(&encData, tex); err != nil {
			return 0, err
		}
		mimeType = "image/png"
	}
	id := ctx.FileID().Name
	imgIdx, err := modeler.WriteImage(doc, id.String()+suffix, mimeType, &encData)
	if err != nil {
		return 0, err
	}
	doc.Textures = append(doc.Textures, &gltf.Texture{
		Sampler: gltf.Index(0),
		Source:  gltf.Index(imgIdx),
	})
	texIdx := uint32(len(doc.Textures) - 1)
	if layers > 1 {
		doc.Textures[texIdx].Extras = map[string]any{"layers": []float32{float32(layers)}}
	}
	if imgOpts != nil && imgOpts.Raw {
		if _, err := ddsR.Seek(0, io.SeekStart); err != nil {
			ctx.Warnf("WriteTexture: dds reader failed to seek start")
			return texIdx, nil
		}
		mimeType = "image/vnd-ms.dds"
		imgIdx, err = modeler.WriteImage(doc, id.String()+suffix+".dds", mimeType, ddsR)
		if err != nil {
			ctx.Warnf("WriteTexture: failed to write dds image to document")
			return texIdx, nil
		}
		doc.Textures[texIdx].Extensions = make(gltf.Extensions)
		msftTextureDDS := make(map[string]uint32)
		msftTextureDDS["source"] = imgIdx
		doc.Textures[texIdx].Extensions["MSFT_texture_dds"] = msftTextureDDS
		if !slices.Contains(doc.ExtensionsUsed, "MSFT_texture_dds") {
			doc.ExtensionsUsed = append(doc.ExtensionsUsed, "MSFT_texture_dds")
		}
	}
	return texIdx, nil
}

// Adds a texture to doc. Returns new texture ID if err != nil.
// postProcess optionally applies image post-processing.
func writeTexture(ctx *extractor.Context, doc *gltf.Document, id stingray.Hash, postProcess func(image.Image) (image.Image, error), imgOpts *ImageOptions, suffix string) (uint32, error) {
	textureId := ctx.OverrideAsset(stingray.NewFileID(id, stingray.Sum("texture")))
	// Check if we've already added this texture
	for j, texture := range doc.Textures {
		if doc.Images[*texture.Source].Name == (textureId.Name.String() + suffix) {
			return uint32(j), nil
		}
	}

	ddsData, err := extr_texture.ExtractDDSData(ctx, textureId)
	if err != nil {
		return 0, err
	}
	ddsR := bytes.NewReader(ddsData)

	return WriteDDS(ctx.WithFileID(textureId), doc, ddsR, postProcess, imgOpts, suffix)
}

func combineIlluminateOcclusionMetallicRoughness(narImg, dataImg image.Image) error {
	narToDataX := float32(dataImg.Bounds().Size().X) / float32(narImg.Bounds().Size().X)
	narToDataY := float32(dataImg.Bounds().Size().Y) / float32(narImg.Bounds().Size().Y)

	narImgNRGBA, ok := narImg.(*image.NRGBA)
	if !ok {
		return fmt.Errorf("combineIlluminateOcclusionMetallicRoughness: unsupported NAR image type")
	}
	dataImgNRGBA, ok := dataImg.(*image.NRGBA)
	if !ok {
		return fmt.Errorf("combineIlluminateOcclusionMetallicRoughness: unsupported illuminate data image type")
	}

	/**
	 * NAR:
	 *	R - normal X
	 *	G - normal Y
	 *	B - ambient occlusion
	 *	A - roughness
	 */
	/**
	 * illuminate_data:
	 *	R - coat roughness
	 *	G - metallic
	 *	B - coat weight
	 *	A - unknown
	 */

	for iY := narImgNRGBA.Rect.Min.Y; iY < narImgNRGBA.Rect.Max.Y; iY++ {
		for iX := narImgNRGBA.Rect.Min.X; iX < narImgNRGBA.Rect.Max.X; iX++ {
			narIdx := narImgNRGBA.PixOffset(iX, iY)
			dataIdx := dataImgNRGBA.PixOffset(min(int(float32(iX)*narToDataX), dataImgNRGBA.Rect.Max.X-1), min(int(float32(iY)*narToDataY), dataImgNRGBA.Rect.Max.Y-1))
			// Move NAR ambient occlusion to red channel
			narImgNRGBA.Pix[narIdx] = narImgNRGBA.Pix[narIdx+2]
			// Move NAR roughness to green channel
			narImgNRGBA.Pix[narIdx+1] = narImgNRGBA.Pix[narIdx+3]
			// Move illuminate data metallic to blue channel
			narImgNRGBA.Pix[narIdx+2] = dataImgNRGBA.Pix[dataIdx+1]
		}
	}
	return nil
}

func postprocessSpeedtreeOcclusionMetallicRoughnessTransmission(tex2Img image.Image) (image.Image, error) {
	tex2ImgNRGBA, ok := tex2Img.(*image.NRGBA)
	if !ok {
		return nil, fmt.Errorf("combineSpeedtreeOcclusionMetallicRoughnessTransmission: unsupported tex2 image type")
	}

	/**
	 * tex2:
	 *	R - subsurface (or specular? idk for sure)
	 *	G - roughness
	 *	B - ambient occlusion
	 *	A - metallic
	 */

	for iY := tex2ImgNRGBA.Rect.Min.Y; iY < tex2ImgNRGBA.Rect.Max.Y; iY++ {
		for iX := tex2ImgNRGBA.Rect.Min.X; iX < tex2ImgNRGBA.Rect.Max.X; iX++ {
			idx := tex2ImgNRGBA.PixOffset(iX, iY)
			//transmission := tex2ImgNRGBA.Pix[idx]
			roughness := tex2ImgNRGBA.Pix[idx+1]
			ao := tex2ImgNRGBA.Pix[idx+2]
			metallic := tex2ImgNRGBA.Pix[idx+3]
			tex2ImgNRGBA.Pix[idx] = ao
			tex2ImgNRGBA.Pix[idx+1] = roughness
			tex2ImgNRGBA.Pix[idx+2] = metallic
			tex2ImgNRGBA.Pix[idx+3] = 255 // transmission
		}
	}
	return tex2Img, nil
}

func combineTankOcclusionMetallicRoughness(narImg, dataImg image.Image) error {
	narToDataX := float32(dataImg.Bounds().Size().X) / float32(narImg.Bounds().Size().X)
	narToDataY := float32(dataImg.Bounds().Size().Y) / float32(narImg.Bounds().Size().Y)

	narImgNRGBA, ok := narImg.(*image.NRGBA)
	if !ok {
		return fmt.Errorf("combineIlluminateOcclusionMetallicRoughness: unsupported NAR image type")
	}
	dataImgNRGBA, ok := dataImg.(*image.NRGBA)
	if !ok {
		return fmt.Errorf("combineIlluminateOcclusionMetallicRoughness: unsupported illuminate data image type")
	}

	/**
	 * NAR:
	 *	R - normal X
	 *	G - normal Y
	 *	B - ambient occlusion
	 *	A - roughness
	 */
	/**
	 * base_color_metal_map:
	 *	R - base color
	 *	G - base color
	 *	B - base color
	 *	A - metalness
	 */

	for iY := narImgNRGBA.Rect.Min.Y; iY < narImgNRGBA.Rect.Max.Y; iY++ {
		for iX := narImgNRGBA.Rect.Min.X; iX < narImgNRGBA.Rect.Max.X; iX++ {
			narIdx := narImgNRGBA.PixOffset(iX, iY)
			dataIdx := dataImgNRGBA.PixOffset(min(int(float32(iX)*narToDataX), dataImgNRGBA.Rect.Max.X-1), min(int(float32(iY)*narToDataY), dataImgNRGBA.Rect.Max.Y-1))
			// Move NAR ambient occlusion to red channel
			narImgNRGBA.Pix[narIdx] = narImgNRGBA.Pix[narIdx+2]
			// Move NAR roughness to green channel
			narImgNRGBA.Pix[narIdx+1] = narImgNRGBA.Pix[narIdx+3]
			// Move base_color_metal_map data to blue channel
			narImgNRGBA.Pix[narIdx+2] = dataImgNRGBA.Pix[dataIdx+3]
		}
	}
	return nil
}

func extractRoughnessOpacity(nroImg image.Image) (image.Image, error) {
	nroImgNRGBA, ok := nroImg.(*image.NRGBA)
	if !ok {
		return nil, fmt.Errorf("extractRoughnessOpacity: unsupported NAR image type")
	}

	/**
	 * NRO:
	 *	R - normal X
	 *	G - normal Y
	 *	B - roughness
	 *	A - opacity
	 */
	for iY := nroImgNRGBA.Rect.Min.Y; iY < nroImgNRGBA.Rect.Max.Y; iY++ {
		for iX := nroImgNRGBA.Rect.Min.X; iX < nroImgNRGBA.Rect.Max.X; iX++ {
			nroIdx := nroImgNRGBA.PixOffset(iX, iY)
			// Move NRO roughness to green channel
			nroImgNRGBA.Pix[nroIdx+1] = nroImgNRGBA.Pix[nroIdx+2]
			// Set metallic to 1 in blue channel
			nroImgNRGBA.Pix[nroIdx+2] = 255
		}
	}
	return nroImgNRGBA, nil
}

// Combines illuminate data/metallic intensity map/base color metal map and NAR into a gltf compliant ao, metallic, roughness map and returns the index
func writeOcclusionMetallicRoughnessTexture(ctx *extractor.Context, doc *gltf.Document, narId, ilDataId stingray.Hash, combineOMR func(image.Image, image.Image) error, imgOpts *ImageOptions) (uint32, error) {
	// Check if we've already added this texture
	textureName := narId.String() + "_" + ilDataId.String() + "_orm"
	for j, texture := range doc.Textures {
		if doc.Images[*texture.Source].Name == textureName {
			return uint32(j), nil
		}
	}

	narR, err := extr_texture.ExtractDDSData(ctx,
		stingray.NewFileID(narId, stingray.Sum("texture")))
	if err != nil {
		return 0, err
	}
	ilDataR, err := extr_texture.ExtractDDSData(ctx,
		stingray.NewFileID(ilDataId, stingray.Sum("texture")))
	if err != nil {
		return 0, err
	}

	narTex, err := dds.Decode(bytes.NewReader(narR), false)
	if err != nil {
		return 0, err
	}

	ilDataTex, err := dds.Decode(bytes.NewReader(ilDataR), false)
	if err != nil {
		return 0, err
	}

	if len(narTex.Images) > 1 || len(ilDataTex.Images) > 1 {
		return 0, fmt.Errorf("NAR or illuminate data are texture arrays, not sure how to handle")
	}

	if err := combineOMR(narTex.Image, ilDataTex.Image); err != nil {
		return 0, err
	}

	var encData bytes.Buffer
	var mimeType string
	if imgOpts != nil && imgOpts.Jpeg {
		quality := jpeg.DefaultQuality
		if imgOpts.JpegQuality != 0 {
			quality = imgOpts.JpegQuality
		}
		if err := jpeg.Encode(&encData, narTex, &jpeg.Options{Quality: quality}); err != nil {
			return 0, err
		}
		mimeType = "image/jpeg"
	} else {
		compression := png.DefaultCompression
		if imgOpts != nil {
			compression = imgOpts.PngCompression
		}
		if err := (&png.Encoder{
			CompressionLevel: compression,
		}).Encode(&encData, narTex); err != nil {
			return 0, err
		}
		mimeType = "image/png"
	}
	imgIdx, err := modeler.WriteImage(doc, textureName, mimeType, &encData)
	if err != nil {
		return 0, err
	}
	doc.Textures = append(doc.Textures, &gltf.Texture{
		Sampler: gltf.Index(0),
		Source:  gltf.Index(imgIdx),
	})
	texIdx := uint32(len(doc.Textures) - 1)
	return texIdx, nil
}

func compareMaterials(ctx *extractor.Context, doc *gltf.Document, mat *material.Material, matIdx uint32, matName string, unitData *datalib.UnitData) bool {
	if doc.Materials[matIdx].Name != matName {
		return false
	}
	for texUsage := range mat.Textures {
		extras := doc.Materials[matIdx].Extras.(map[string]any)
		texIdxInterface, contains := extras[ctx.LookupThinHash(texUsage)]
		if !contains {
			continue
		}
		texIdx, ok := texIdxInterface.(uint32)
		if !ok {
			continue
		}
		texture := doc.Textures[texIdx]
		imgName := doc.Images[*texture.Source].Name
		materialTexName := mat.Textures[texUsage].String()
		texUsageStr, ok := ctx.ThinHashes()[texUsage]
		if unitData != nil && ok {
			switch texUsageStr {
			case "material_lut":
				if unitData.MaterialLut.Value == 0 {
					break
				}
				materialTexName = unitData.MaterialLut.String()
			case "pattern_lut":
				if unitData.PatternLut.Value == 0 {
					break
				}
				materialTexName = unitData.PatternLut.String()
			case "cape_lut":
				if unitData.CapeLut.Value == 0 {
					break
				}
				materialTexName = unitData.CapeLut.String()
			case "base_data":
				if unitData.BaseData.Value == 0 {
					break
				}
				materialTexName = unitData.BaseData.String()
			case "decal_sheet":
				if unitData.DecalSheet.Value == 0 {
					break
				}
				materialTexName = unitData.DecalSheet.String()
			}
		}
		if imgName != materialTexName {
			return false
		}
	}
	return true
}

func loadImage(ctx *extractor.Context, imgHash stingray.Hash) (image.Image, error) {
	ddsData, err := extr_texture.ExtractDDSData(ctx, stingray.NewFileID(imgHash, stingray.Sum("texture")))
	if err != nil {
		return nil, err
	}
	tex, err := dds.Decode(bytes.NewReader(ddsData), false)
	if err != nil {
		return nil, err
	}

	if len(tex.Images) > 1 {
		tex = dds.StackLayers(tex)
	}
	return tex.Image, nil
}

// If the building's vertex shader only reads UV map 0, then the decal UVs are found on UV map 0
// If both UV maps 0 and 1 are read, then the decal UVs are UV map 1
func checkBuildingShaderDecalUV(ctx *extractor.Context, mat *material.Material) (uint32, error) {
	gpuData, err := ctx.Read(stingray.NewFileID(mat.BaseMaterial, stingray.Sum("material")), stingray.DataGPU)
	if err != nil {
		return 0, err
	}
	materialGpu, err := material.LoadGPU(bytes.NewReader(gpuData))
	if err != nil {
		return 0, err
	}

	inputTexcoordSemanticIndices := make([]uint32, 0)
	for _, block := range materialGpu.ShaderPrograms.ProgramBlocks {
		for _, program := range block.Programs {
			var vertexShader *material.Shader
			if program.VertexShader != nil {
				vertexShader = program.VertexShader
			} else if program.InstancedVertexShader != nil {
				vertexShader = program.InstancedVertexShader
			} else {
				continue
			}
			for _, element := range vertexShader.InputSignature.Elements {
				if element.Name == "TEXCOORD" {
					inputTexcoordSemanticIndices = append(inputTexcoordSemanticIndices, element.SemanticIndex)
				}
			}
			if slices.Contains(inputTexcoordSemanticIndices, 0) && slices.Contains(inputTexcoordSemanticIndices, 1) {
				return 1, nil
			}
			return 0, nil
		}
	}
	return 0, nil
}

func AddDummyMaterial(doc *gltf.Document, name string) *uint32 {
	for i, mat := range doc.Materials {
		if mat.Name == name {
			return gltf.Index(uint32(i))
		}
	}
	material := gltf.Index(uint32(len(doc.Materials)))
	doc.Materials = append(doc.Materials, &gltf.Material{
		Name: name,
		PBRMetallicRoughness: &gltf.PBRMetallicRoughness{
			BaseColorFactor: &[4]float32{1.0, 1.0, 1.0, 1.0},
		},
		Extras: map[string]any{
			"keep": true,
		},
	})
	doc.Images = append(doc.Images, &gltf.Image{Name: "dummy", URI: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAANmVYSWZNTQAqAAAAGAAAAEgAAAABAAAASAAAAAEAAgEaAAUAAAABAAAACAEbAAUAAAABAAAAEAAAAACQeO+8AAAACW9GRnMAAAAAAAAAAADaKrbOAAAACXBIWXMAAAsSAAALEgHS3X78AAAADUlEQVQIHWNgYGD4DwABBAEAHnOcQAAAAABJRU5ErkJggg=="})
	return material
}

func AddColorGradingLUT(ctx *extractor.Context, doc *gltf.Document, colorGradingDDS bytes.Buffer, matInfo *material.Material) {
	colorGradingName := ctx.ColorGrading()
	if ctx.ColorGrading().Value == 0x0 {
		colorGradingName = stingray.Sum("identity")
	}
	colorGradingId := stingray.NewFileID(colorGradingName, stingray.Sum("texture"))
	colorGradingOpts := &ImageOptions{PngCompression: png.DefaultCompression, Jpeg: false, Raw: true}
	_, err := WriteDDS(ctx.WithFileID(colorGradingId), doc, bytes.NewReader(colorGradingDDS.Bytes()), nil, colorGradingOpts, "")
	if err != nil {
		ctx.Warnf("Speedtree: writing asset grading lut to document: %v", err)
	}

	matInfo.Textures[stingray.Sum("asset_color_grading_lut").Thin()] = colorGradingName
}

func getShaderSettings(ctx *extractor.Context, fileId stingray.FileID, name stingray.ThinHash) (toReturn []d3dops.Variable) {
	gpuR, err := ctx.Open(fileId, stingray.DataGPU)
	if err != nil {
		return nil
	}
	matGpu, err := material.LoadGPU(gpuR)
	if err != nil {
		return nil
	}

	defer func() {
		if r := recover(); r != nil {
			ctx.Warnf("shader %v.%v failed to parse shader settings: %v", ctx.LookupHash(fileId.Name), ctx.LookupHash(fileId.Type), r)
		}
	}()

	toReturn = make([]d3dops.Variable, 0)
	for _, shaderProgram := range matGpu.ShaderPrograms.ProgramBlocks {
		for _, program := range shaderProgram.Programs {
			shaders := []*material.Shader{
				program.VertexShader,
				program.PixelShader,
				program.DomainShader,
				program.HullShader,
				program.InstancedVertexShader,
			}

			for _, shader := range shaders {
				if shader == nil {
					continue
				}
				for _, cbuf := range shader.ResourceDefinitions.ConstantBuffers {
					for _, variable := range cbuf.Variables {
						if stingray.Sum(variable.Name).Thin() == name {
							toReturn = append(toReturn, variable)
						}
					}
				}
			}
		}
	}
	return
}

var decalBaseMaterialsWithColorMap []stingray.Hash = []stingray.Hash{
	stingray.Sum("content/art_shared/base_shaders/decals/decal_simple"),
	stingray.Sum("content/art_shared/base_shaders/decals/decal_atlas"),
	stingray.Sum("content/art_shared/base_shaders/decals/decal_liquid"),
	stingray.Sum("content/art_shared/base_shaders/decals/decal_pom"),
	stingray.Sum("content/art_shared/base_shaders/decals/decal_tint"),
}

func AddMaterial(ctx *extractor.Context, mat *material.Material, doc *gltf.Document, imgOpts *ImageOptions, matSlot stingray.ThinHash, matName string, unitData *datalib.UnitData) (uint32, error) {
	cfg := ctx.Config()

	// Avoid duplicating material if it already is added to document
	for i := range doc.Materials {
		if compareMaterials(ctx, doc, mat, uint32(i), matName, unitData) {
			return uint32(i), nil
		}
	}
	usedTextures := make(map[string]uint32)
	var baseColorTexture *gltf.TextureInfo
	var metallicRoughnessTexture *gltf.TextureInfo
	var emissiveTexture *gltf.TextureInfo
	var normalTexture *gltf.NormalTexture
	var occlusionTexture *gltf.OcclusionTexture
	var coatTexture *gltf.TextureInfo
	var postProcess func(image.Image) (image.Image, error)
	var albedoPostProcess func(image.Image) (image.Image, error) = postProcessToOpaque
	var normalPostProcess func(image.Image) (image.Image, error) = postProcessReconstructNormalZ
	var colorFactor [4]float32
	var emissiveFactor [3]float32
	var emissiveStrength float32 = 1.0
	var alphaCutoff float32 = 0.5
	var alphaMode gltf.AlphaMode = gltf.AlphaOpaque
	var doubleSided bool = false
	origImgOpts := imgOpts
	lutImgOpts := &ImageOptions{
		Jpeg:           imgOpts.Jpeg,
		JpegQuality:    imgOpts.JpegQuality,
		PngCompression: imgOpts.PngCompression,
		Raw:            true,
	}
	for texUsage := range mat.Textures {
		texUsageStr, ok := ctx.ThinHashes()[texUsage]
		if !ok {
			ctx.Warnf("unknown texture usage hash %v", texUsage.String())
			continue
		}
		switch texUsageStr {
		case "albedo_iridescence", "tex0", "color_roughness", "color_specular_b", "albedo_blend_tex", "albedo_tex":
			albedoPostProcess = nil
			fallthrough
		case "covering_albedo":
			fallthrough
		case "input_image":
			fallthrough
		case "reticle_texture":
			index, err := writeTexture(ctx, doc, mat.Textures[texUsage], albedoPostProcess, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", texUsageStr, err)
				continue
			}
			baseColorTexture = &gltf.TextureInfo{
				Index: index,
			}
			usedTextures[texUsageStr] = index
			albedoPostProcess = postProcessToOpaque
		case "albedo", "albedoopacity_01":
			albedoAlphaOpaque, err := isAlphaOpaque(ctx, mat.Textures[texUsage])
			if err != nil {
				ctx.Warnf("isAlphaOpaque: %v: %v", texUsageStr, err)
				continue
			}
			if !albedoAlphaOpaque {
				albedoAlphaClip, err := isAlphaClip(ctx, mat.Textures[texUsage])
				if err != nil {
					ctx.Warnf("isAlphaClip: %v: %v", texUsageStr, err)
					continue
				}
				if albedoAlphaClip || texUsageStr == "albedoopacity_01" {
					alphaMode = gltf.AlphaMask
				} else {
					alphaMode = gltf.AlphaBlend
				}
				doubleSided = true
				albedoPostProcess = nil
			}
			index, err := writeTexture(ctx, doc, mat.Textures[texUsage], albedoPostProcess, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", texUsageStr, err)
				continue
			}
			baseColorTexture = &gltf.TextureInfo{
				Index: index,
			}
			usedTextures[texUsageStr] = index
			albedoPostProcess = postProcessToOpaque
		case "index_emissive":
			lutColorHash, ok := mat.Textures[stingray.Sum("lut_color").Thin()]
			if !ok {
				ctx.Warnf("writeTexture: %v: lut_color texture not found!", texUsageStr)
				continue
			}
			var err error
			albedoPostProcess, err = createPostProcessLutColor(ctx, lutColorHash)
			if err != nil {
				albedoPostProcess = postProcessToOpaque
				ctx.Warnf("writeTexture: %v: %v", texUsageStr, err)
				continue
			}
			fallthrough
		case "albedo_emissive", "base_color_emissive_map":
			index, err := writeTexture(ctx, doc, mat.Textures[texUsage], albedoPostProcess, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", texUsageStr, err)
				continue
			}
			baseColorTexture = &gltf.TextureInfo{
				Index: index,
			}
			emissiveColorSetting, ok := mat.Settings[stingray.Sum("emissive_color").Thin()]
			if !ok {
				ctx.Warnf("material %v has %v texture but no emissive_color", matName, texUsageStr)
				continue
			}
			postProcessEmissiveColor, err := createPostProcessEmissiveColor(emissiveColorSetting, 3)
			if texUsageStr == "index_emissive" {
				// IndexEmissive uses the green channel for emissive strength
				postProcessEmissiveColor, err = createPostProcessEmissiveColor(emissiveColorSetting, 1)
			}
			if err != nil {
				ctx.Warnf("createPostProcessEmissiveColor: %v", err)
				continue
			}
			emissiveIndex, err := writeTexture(ctx, doc, mat.Textures[texUsage], postProcessEmissiveColor, imgOpts, "_emissive")
			if err != nil {
				return 0, err
			}
			emissiveTexture = &gltf.TextureInfo{
				Index: emissiveIndex,
			}
			emissiveFactor[0] = 1.0
			emissiveFactor[1] = 1.0
			emissiveFactor[2] = 1.0
			emissiveStrengthSetting, ok := mat.Settings[stingray.Sum("emissive_intensity").Thin()]
			if !ok {
				emissiveStrengthSetting, ok = mat.Settings[stingray.Sum("emissive_mult").Thin()]
			}
			if !ok {
				emissiveStrengthSetting, ok = mat.Settings[stingray.Sum("emissive_strength").Thin()]
			}
			if !ok || len(emissiveStrengthSetting) == 0 {
				continue
			}
			emissiveStrength = emissiveStrengthSetting[0]
			albedoPostProcess = postProcessToOpaque
		case "base_color_metal_map":
			opacityClipMapHash, ok := mat.Textures[stingray.Sum("opacity_clip_map").Thin()]
			if ok {
				var err error
				albedoPostProcess, err = createPostProcessOpacityClip(ctx, opacityClipMapHash)
				if err != nil {
					albedoPostProcess = postProcessToOpaque
					ctx.Warnf("failed to create opacity clip postprocess: %v", err)
				}
			}
			index, err := writeTexture(ctx, doc, mat.Textures[texUsage], albedoPostProcess, imgOpts, "_post")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", texUsageStr, err)
				continue
			}
			rawIndex, err := writeTexture(ctx, doc, mat.Textures[texUsage], nil, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", texUsageStr, err)
				continue
			}
			usedTextures[texUsageStr] = rawIndex
			baseColorTexture = &gltf.TextureInfo{
				Index: index,
			}
			albedoPostProcess = postProcessToOpaque
		case "emissive_map":
			colourSetting, ok := mat.Settings[stingray.Sum("colour").Thin()]
			if ok {
				colorFactor[0] = colourSetting[0]
				colorFactor[1] = colourSetting[1]
				colorFactor[2] = colourSetting[2]
				colorFactor[3] = 1.0
			}
			emissiveColorSetting, ok := mat.Settings[stingray.Sum("emissive_color").Thin()]
			if !ok {
				emissiveColorSetting, ok = mat.Settings[stingray.Sum("emissive").Thin()]
			}
			if !ok {
				ctx.Warnf("material %v has %v texture but no emissive_color setting", matName, texUsageStr)
				continue
			}
			useEmissiveMapSetting, ok := mat.Settings[stingray.Sum("use_emissive_map").Thin()]

			if ok && useEmissiveMapSetting[0] > 0 {
				postProcessEmissiveColor, err := createPostProcessEmissiveColor(emissiveColorSetting, 3)
				if err != nil {
					ctx.Warnf("createPostProcessEmissiveColor: %v", err)
					continue
				}
				emissiveIndex, err := writeTexture(ctx, doc, mat.Textures[texUsage], postProcessEmissiveColor, imgOpts, "_emissive")
				if err != nil {
					return 0, err
				}
				emissiveTexture = &gltf.TextureInfo{
					Index: emissiveIndex,
				}
				emissiveFactor[0] = 1.0
				emissiveFactor[1] = 1.0
				emissiveFactor[2] = 1.0
			} else if !ok {
				emissiveIndex, err := writeTexture(ctx, doc, mat.Textures[texUsage], postProcessToOpaque, imgOpts, "_emissive")
				if err != nil {
					return 0, err
				}
				emissiveTexture = &gltf.TextureInfo{
					Index: emissiveIndex,
				}
				emissiveFactor[0] = 1.0
				emissiveFactor[1] = 1.0
				emissiveFactor[2] = 1.0
			} else {
				emissiveFactor[0] = emissiveColorSetting[0]
				emissiveFactor[1] = emissiveColorSetting[1]
				emissiveFactor[2] = emissiveColorSetting[2]
			}
			emissiveStrengthSetting, ok := mat.Settings[stingray.Sum("emissive_intensity").Thin()]
			if !ok {
				emissiveStrengthSetting, ok = mat.Settings[stingray.Sum("emissive_mult").Thin()]
			}
			if !ok {
				emissiveStrengthSetting, ok = mat.Settings[stingray.Sum("emissive_strength").Thin()]
			}
			if !ok || len(emissiveStrengthSetting) == 0 {
				continue
			}
			emissiveStrength = emissiveStrengthSetting[0]
			albedoPostProcess = postProcessToOpaque
		case "color_map":
			if slices.Contains(decalBaseMaterialsWithColorMap, mat.BaseMaterial) {
				albedoPostProcess = nil
			}
			colorSetting, colorOk := mat.Settings[stingray.Sum("base_color").Thin()]
			useColorMapSetting, useOk := mat.Settings[stingray.Sum("use_color_map").Thin()]

			if colorOk && useOk && useColorMapSetting[0] == 0 {
				colorFactor[0] = colorSetting[0]
				colorFactor[1] = colorSetting[1]
				colorFactor[2] = colorSetting[2]
				colorFactor[3] = 1.0
			} else {
				index, err := writeTexture(ctx, doc, mat.Textures[texUsage], albedoPostProcess, imgOpts, "")
				if err != nil {
					ctx.Warnf("writeTexture: %v: %v", texUsageStr, err)
					continue
				}
				baseColorTexture = &gltf.TextureInfo{
					Index: index,
				}
				usedTextures[texUsageStr] = index
			}
			albedoPostProcess = postProcessToOpaque
		case "normal_specular_ao", "base_data":
			// GLTF normals will look wonky, but our own material will be able to use the specular+ao in this map
			// in blender
			normalPostProcess = nil
			fallthrough
		case "normal":
			fallthrough
		case "normals":
			fallthrough
		case "normal_map":
			fallthrough
		case "covering_normal":
			fallthrough
		case "NAC":
			useNormalMapAlphaSetting, ok := mat.Settings[stingray.Sum("use_normal_map_alpha").Thin()]
			if ok && useNormalMapAlphaSetting[0] == 0 {
				normalPostProcess = postProcessReconstructNormalZ
			}
			var normalScale float32 = 1.0
			useNormalMapSetting, ok := mat.Settings[stingray.Sum("use_normal_map").Thin()]
			if ok && useNormalMapSetting[0] == 0 {
				normalScale = 0.0
			}
			hash := mat.Textures[texUsage]
			if unitData != nil && texUsageStr == "base_data" && unitData.BaseData.Value != 0 {
				hash = unitData.BaseData
			}
			index, err := writeTexture(ctx, doc, hash, normalPostProcess, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			normalTexture = &gltf.NormalTexture{
				Index: gltf.Index(index),
				Scale: gltf.Float(normalScale),
			}
			usedTextures[texUsageStr] = index
			normalPostProcess = postProcessReconstructNormalZ
		case "tex_normals":
			hash := mat.Textures[texUsage]
			index, err := writeTexture(ctx, doc, hash, postProcessReconstructNormalZ, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			normalTexture = &gltf.NormalTexture{
				Index: gltf.Index(index),
			}
			usedTextures[texUsageStr] = index
			index, err = writeTexture(ctx, doc, hash, postProcessTexNormalsToRoughness, imgOpts, "_roughness")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			metallicRoughnessTexture = &gltf.TextureInfo{
				Index: index,
			}
		case "tex1":
			hash := mat.Textures[texUsage]
			index, err := writeTexture(ctx, doc, hash, postProcessReconstructNormalZFlipY, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			normalTexture = &gltf.NormalTexture{
				Index: gltf.Index(index),
			}
			usedTextures[texUsageStr] = index
		case "nar_tex":
			hash := mat.Textures[texUsage]
			index, err := writeTexture(ctx, doc, hash, postProcessNormalFlipY, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			normalTexture = &gltf.NormalTexture{
				Index: gltf.Index(index),
			}
			usedTextures[texUsageStr] = index
		case "tex2":
			hash := mat.Textures[texUsage]
			index, err := writeTexture(ctx, doc, hash, postprocessSpeedtreeOcclusionMetallicRoughnessTransmission, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			metallicRoughnessTexture = &gltf.TextureInfo{
				Index: index,
			}
			occlusionTexture = &gltf.OcclusionTexture{
				Index: gltf.Index(index),
			}
			usedTextures[texUsageStr] = index
		case "normal_xy_roughness_opacity":
			hash := mat.Textures[texUsage]
			index, err := writeTexture(ctx, doc, hash, postProcessReconstructNormalZ, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			normalTexture = &gltf.NormalTexture{
				Index: gltf.Index(index),
			}
			roughnessIndex, err := writeTexture(ctx, doc, hash, extractRoughnessOpacity, imgOpts, "_r")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			metallicRoughnessTexture = &gltf.TextureInfo{
				Index: roughnessIndex,
			}
			baseColor, ok := mat.Settings[stingray.Sum("base_color").Thin()]
			if !ok {
				continue
			}
			postProcessToColor, err := createPostProcessToColor(baseColor)
			if err != nil {
				ctx.Warnf("createPostProcessToColor: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			colorOpacityIndex, err := writeTexture(ctx, doc, hash, postProcessToColor, imgOpts, "_bco")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			baseColorTexture = &gltf.TextureInfo{
				Index: colorOpacityIndex,
			}
			alphaMode = gltf.AlphaBlend
		case "NAR", "normal_xy_ao_rough_map", "nar":
			hash := mat.Textures[texUsage]
			index, err := writeTexture(ctx, doc, hash, postProcessReconstructNormalZ, imgOpts, "_rec")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			normalTexture = &gltf.NormalTexture{
				Index: gltf.Index(index),
			}
			rawIndex, err := writeTexture(ctx, doc, hash, nil, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			usedTextures[texUsageStr] = rawIndex
			combineORM := combineIlluminateOcclusionMetallicRoughness
			illuminateDataHash, ok := mat.Textures[stingray.Sum("illuminate_data").Thin()]
			if !ok {
				// Did they just rename it from illuminate data?
				illuminateDataHash, ok = mat.Textures[stingray.Sum("metallic_intensity_map").Thin()]
			}
			if !ok {
				illuminateDataHash, ok = mat.Textures[stingray.Sum("base_color_metal_map").Thin()]
				if ok {
					combineORM = combineTankOcclusionMetallicRoughness
				}
			}
			if metallicRoughnessTexture == nil && ok {
				metallicRoughnessIndex, err := writeOcclusionMetallicRoughnessTexture(ctx, doc, hash, illuminateDataHash, combineORM, imgOpts)
				if err != nil {
					ctx.Warnf("writeOcclusionMetallicRoughnessTexture: %v", err)
					continue
				}
				metallicRoughnessTexture = &gltf.TextureInfo{
					Index: metallicRoughnessIndex,
				}
			}
			if occlusionTexture == nil && ok {
				occlusionIndex, err := writeOcclusionMetallicRoughnessTexture(ctx, doc, hash, illuminateDataHash, combineORM, imgOpts)
				if err != nil {
					ctx.Warnf("writeOcclusionMetallicRoughnessTexture: %v", err)
					continue
				}
				occlusionTexture = &gltf.OcclusionTexture{
					Index: gltf.Index(occlusionIndex),
				}
			}
		case "illuminate_data", "metallic_intensity_map":
			hash := mat.Textures[texUsage]
			index, err := writeTexture(ctx, doc, hash, postProcessIlluminateClearcoat, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			coatTexture = &gltf.TextureInfo{
				Index: index,
			}
			narHash, ok := mat.Textures[stingray.Sum("NAR").Thin()]
			if !ok {
				narHash, ok = mat.Textures[stingray.Sum("normal_xy_ao_rough_map").Thin()]
			}
			if !ok {
				narHash, ok = mat.Textures[stingray.Sum("nar").Thin()]
			}
			if metallicRoughnessTexture == nil && ok {
				metallicRoughnessIndex, err := writeOcclusionMetallicRoughnessTexture(ctx, doc, narHash, hash, combineIlluminateOcclusionMetallicRoughness, imgOpts)
				if err != nil {
					ctx.Warnf("writeOcclusionMetallicRoughnessTexture: %v", err)
					continue
				}
				metallicRoughnessTexture = &gltf.TextureInfo{
					Index: metallicRoughnessIndex,
				}
			}
			if occlusionTexture == nil && ok {
				occlusionIndex, err := writeOcclusionMetallicRoughnessTexture(ctx, doc, narHash, hash, combineIlluminateOcclusionMetallicRoughness, imgOpts)
				if err != nil {
					ctx.Warnf("writeOcclusionMetallicRoughnessTexture: %v", err)
					continue
				}
				occlusionTexture = &gltf.OcclusionTexture{
					Index: gltf.Index(occlusionIndex),
				}
			}
		case "mra":
			index, err := writeTexture(ctx, doc, mat.Textures[texUsage], postProcessMRA, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			metallicRoughnessTexture = &gltf.TextureInfo{
				Index: index,
			}
			occlusionTexture = &gltf.OcclusionTexture{
				Index: gltf.Index(index),
			}
			usedTextures[texUsageStr] = index
		case "emissive_color":
			fallthrough
		case "lens_emissive_texture":
			index, err := writeTexture(ctx, doc, mat.Textures[texUsage], postProcess, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			emissiveTexture = &gltf.TextureInfo{
				Index: index,
			}
			emissiveFactor[0] = 1.0
			emissiveFactor[1] = 1.0
			emissiveFactor[2] = 1.0
			usedTextures[texUsageStr] = index
		case "material_lut":
			fallthrough
		case "texture_lut":
			fallthrough
		case "cape_lut":
			fallthrough
		case "lut_emissive":
			fallthrough
		case "blood_lut":
			fallthrough
		case "brdf_lut":
			fallthrough
		case "color_lut":
			fallthrough
		case "color_roughness_lut":
			fallthrough
		case "continents_LUT":
			fallthrough
		case "corporate_color_roughness_lut":
			fallthrough
		case "eye_lut":
			fallthrough
		case "minimap_lut":
			fallthrough
		case "moon_lut":
			fallthrough
		case "palette_lut":
			fallthrough
		case "specular_brdf_lut":
			fallthrough
		case "asset_color_grading_lut":
			fallthrough
		case "pattern_lut":
			// Save raw DDS for all LUT types, to later be processed into exr
			imgOpts = lutImgOpts
			hash := mat.Textures[texUsage]
			if unitData != nil && texUsageStr == "material_lut" && unitData.MaterialLut.Value != 0 {
				hash = unitData.MaterialLut
			} else if unitData != nil && texUsageStr == "pattern_lut" && unitData.PatternLut.Value != 0 {
				hash = unitData.PatternLut
			} else if unitData != nil && texUsageStr == "cape_lut" && unitData.CapeLut.Value != 0 {
				hash = unitData.CapeLut
			}
			index, err := writeTexture(ctx, doc, hash, postProcess, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			usedTextures[texUsageStr] = index
			imgOpts = origImgOpts
		case "smoke_pack", "ground_albedo", "ground_nar", "vista_detail_albedo", "vista_detail_nar", "base_normal_ao", "detail_normal_1", "texture_map_02", "clearcoat_roughness_ao_spec", "sclar_field_opacity", "water_normal_map", "water_noise", "flow_map", "water_pack_1", "water_pack_2", "distortion_tex", "concrete_sampler", "base_normal_ao_dirt", "triplanar_detail_albedo", "triplanar_detail_data", "weathering_albedo", "weathering_nar", "detail_mask_", "emissive_f_stop_10_intensity_map", "water_disruption_mask", "texture_map_0b1b5dad", "emissive_texture", "displacement_tex", "displacement_map", "snow_mask_texture", "glint_sample", "pattern_masks_array", "composite_array", "customization_camo_tiler_array", "customization_material_detail_tiler_array", "decal_sheet", "id_masks_array", "Detail_Data", "surface_data_array", "pattern_data", "texture_map_319d3bb5", "metal_surface_data", "concrete_surface_data", "bcm_tex_a", "bcm_tex_b", "nar_tex_a", "nar_tex_b", "blend_tex_mask", "mask", "albedo_array", "normal_array", "emissive", "noise_map_01", "noise_map_02", "edge_noise_map", "grayscale_skin", "noise_tiler_mask", "base_tiler_nar", "base_tiler_nan", "detail_trimsheet_metallic_ceramic_masking", "ceramic_detail_tiler_basecolor", "ceramic_detail_tiler_nar", "rock_detail_tiler_basecolor", "rock_detail_tiler_nar", "detail_trimsheet_nar", "metallic_lut", "blood_splatter_tiler", "bug_splatter_tiler", "weathering_dirt", "weathering_special", "cape_tear", "cape_scalar_fields", "cape_gradient":
			hash := mat.Textures[texUsage]
			if unitData != nil && texUsageStr == "decal_sheet" && unitData.DecalSheet.Value != 0 {
				hash = unitData.DecalSheet
			}
			if unitData != nil && texUsageStr == "cape_scalar_fields" && unitData.DecalScalarFields.Value != 0 {
				hash = unitData.DecalScalarFields
			}
			if unitData != nil && texUsageStr == "cape_gradient" && unitData.CapeGradient.Value != 0 {
				hash = unitData.CapeGradient
			}
			index, err := writeTexture(ctx, doc, hash, postProcess, imgOpts, "")
			if err != nil {
				ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
				continue
			}
			usedTextures[texUsageStr] = index
			if (texUsageStr == "id_masks_array" || texUsageStr == "pattern_masks_array") && doc.Textures[index].Extras != nil {
				extras, ok := doc.Textures[index].Extras.(map[string]any)
				if !ok {
					continue
				}
				layersAny, ok := extras["layers"]
				if !ok {
					continue
				}
				layers, ok := layersAny.([]float32)
				if !ok {
					continue
				}
				settingName := "fd_id_mask_layers"
				if texUsageStr == "pattern_masks_array" {
					settingName = "fd_pattern_mask_layers"
				}
				mat.Settings[stingray.Sum(settingName).Thin()] = layers
			}
		case "lens_cutout_texture":
			fallthrough
		case "scorch_marks":
			fallthrough
		case "subsurface_opacity":
			fallthrough
		case "dirt_map":
			fallthrough
		case "noise_array":
			fallthrough
		case "light_bleed_map":
			fallthrough
		case "distortion_map":
			fallthrough
		case "weathering_data_mask":
			fallthrough
		case "wound_data":
			fallthrough
		case "wound_derivative":
			if cfg.Unit.AllTextures {
				index, err := writeTexture(ctx, doc, mat.Textures[texUsage], postProcess, imgOpts, "")
				if err != nil {
					ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
					continue
				}
				usedTextures[texUsageStr] = index
			}
		case "wound_normal":
			if cfg.Unit.AllTextures {
				index, err := writeTexture(ctx, doc, mat.Textures[texUsage], postProcessReconstructNormalZ, imgOpts, "")
				if err != nil {
					ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
					continue
				}
				usedTextures[texUsageStr] = index
			}
		default:
			if cfg.Unit.AllTextures {
				ctx.Warnf("addMaterial: unknown/unhandled texture usage %v in material %v", ctx.LookupThinHash(texUsage), matName)
				index, err := writeTexture(ctx, doc, mat.Textures[texUsage], postProcess, imgOpts, "")
				if err != nil {
					ctx.Warnf("writeTexture: %v: %v", ctx.LookupThinHash(texUsage), err)
					continue
				}
				usedTextures[texUsageStr] = index
			}
		}
	}

	materialSettingsAndTextures := make(map[string]any)
	materialSettingsAndTextures["filediver_material_name"] = ctx.LookupHash(ctx.FileID().Name)
	for usage, texIdx := range usedTextures {
		materialSettingsAndTextures[usage] = texIdx
	}

	for setting, value := range mat.Settings {
		materialSettingsAndTextures[ctx.LookupThinHash(setting)] = value
	}

	if _, contains := materialSettingsAndTextures["material_lut"]; contains {
		if mat.BaseMaterial.Value == 0x8e7efcdf45ac19cf {
			materialSettingsAndTextures["fd_transparency_enabled"] = []float32{1.0}
		} else {
			materialSettingsAndTextures["fd_transparency_enabled"] = []float32{0.0}
		}
	}

	// Fix gloom warrior opacity since we use a shared material between the opaque bug bodies and transparent wings
	if offsetAny, contains := materialSettingsAndTextures["opacity_offset"]; contains {
		offset, ok := offsetAny.([]float32)
		if hash, contains := mat.Textures[stingray.Sum("sclar_field_opacity").Thin()]; contains && ok && hash == stingray.Sum("content/art_shared/textures/dummy_all_grey") && offset[0] < 0 {
			materialSettingsAndTextures["opacity_offset"] = []float32{0.0}
		}
	}

	if _, contains := materialSettingsAndTextures["decal_id"]; contains {
		fileId := ctx.FileID()
		if mat.BaseMaterial.Value != 0x0 {
			fileId.Name = mat.BaseMaterial
		}
		decalIdUsages := getShaderSettings(ctx, fileId, stingray.Sum("decal_id").Thin())
		if len(decalIdUsages) > 0 {
			used := slices.ContainsFunc(decalIdUsages, func(variable d3dops.Variable) bool {
				return (variable.Flags & d3dops.ShaderVariableFlags_Used) != 0
			})
			if !used {
				materialSettingsAndTextures["decal_id"] = "unused"
			}
		}
	}

	if _, contains := materialSettingsAndTextures["dirt_color"]; contains {
		planet := ctx.GetPlanet()
		materialSettingsAndTextures["dirt_color"] = ctx.EnvironmentMap()[planet.PlanetType].DirtColor
	}

	snowRockBase := stingray.Sum("content/art_shared/base_shaders/rock_snow")
	if mat.BaseMaterial == snowRockBase || ctx.FileID().Name == snowRockBase {
		settings := entity.GetSnowSettings(ctx)
		for key, value := range settings {
			materialSettingsAndTextures[ctx.LookupThinHash(key)] = value
		}
		snowGlintTiler := ctx.OverrideAsset(stingray.NewFileID(stingray.Sum("content/art_shared/textures/glitter_tiler"), stingray.Sum("texture")))
		index, err := writeTexture(ctx, doc, snowGlintTiler.Name, postProcess, imgOpts, "")
		if err != nil {
			ctx.Warnf("writeTexture: snow_glint_tiler: %v", err)
		} else {
			materialSettingsAndTextures["snow_glint_tiler"] = index
		}

		snowPNRBArray := ctx.OverrideAsset(stingray.NewFileID(stingray.Sum("content/env_shared_arctic/assets/textures/snow_pnrb_array"), stingray.Sum("texture")))
		index, err = writeTexture(ctx, doc, snowPNRBArray.Name, postProcess, imgOpts, "")
		if err != nil {
			ctx.Warnf("writeTexture: snow_pnrb_array: %v", err)
		} else {
			materialSettingsAndTextures["snow_pnrb_array"] = index
		}
	}

	iceRockBase := stingray.Sum("content/art_shared/base_shaders/rock_ice")
	if mat.BaseMaterial == iceRockBase || ctx.FileID().Name == iceRockBase {
		materialSettingsAndTextures["fd_rock_ice"] = true
	}

	entityHash := ctx.FileID().Name
	if cfg.Unit.EntityName != "" {
		newHash, err := stingray.ParseOrSum(cfg.Unit.EntityName)
		if err == nil {
			entityHash = newHash
		}
	}
	{
		materialVariablesComponentData, err := datalib.GetMaterialVariablesComponentDataForHash(entityHash)
		if err == nil {
			var materialVariablesComponent datalib.MaterialVariablesComponent
			if _, err := binary.Decode(materialVariablesComponentData, binary.LittleEndian, &materialVariablesComponent); err != nil {
				return 0, err
			}
			for _, variable := range materialVariablesComponent.Variables {
				if variable.VariableName.Value == 0x0 {
					continue
				}
				if variable.MaterialSlotName.Value != 0x0 && variable.MaterialSlotName != matSlot {
					continue
				}
				materialSettingsAndTextures[ctx.LookupThinHash(variable.VariableName)] = variable.Value
			}
		}
	}

	_, hasTextureLut := mat.Textures[stingray.Sum("texture_lut").Thin()]
	_, hasSurfaceDataArray := mat.Textures[stingray.Sum("surface_data_array").Thin()]
	_, hasDetailData := mat.Textures[stingray.Sum("Detail_Data").Thin()]
	_, hasDecalSheet := mat.Textures[stingray.Sum("decal_sheet").Thin()]
	isBuildingMaterial := hasTextureLut && hasSurfaceDataArray && hasDetailData && hasDecalSheet
	if isBuildingMaterial {
		decalUVIndex, err := checkBuildingShaderDecalUV(ctx, mat)
		if err != nil {
			ctx.Warnf("failed to determine building material's decal uvmap, defaulting to uvmap 0")
		}
		materialSettingsAndTextures["filediver_decal_uvmap"] = decalUVIndex
	}

	if len(mat.Settings) != 0 {
		opacity_threshold, ok := mat.Settings[stingray.Sum("opacity_threshold").Thin()]
		_, hasClipMap := mat.Textures[stingray.Sum("opacity_clip_map").Thin()]
		_, isTreeMaterial := mat.Textures[stingray.Sum("tex0").Thin()]
		if ok && (hasClipMap || isTreeMaterial) && opacity_threshold[0] > 0 {
			alphaCutoff = opacity_threshold[0]
			alphaMode = gltf.AlphaMask
			doubleSided = true
		} else if ok && !hasClipMap && opacity_threshold[0] > 0 {
			alphaCutoff = opacity_threshold[0]
			alphaMode = gltf.AlphaBlend
			doubleSided = true
		} else if !ok && hasClipMap {
			alphaMode = gltf.AlphaMask
		}

		colorSetting, ok := mat.Settings[stingray.Sum("color").Thin()]
		if ok && len(colorSetting) >= 3 && len(mat.Textures) == 0 {
			colorFactor[0] = colorSetting[0]
			colorFactor[1] = colorSetting[1]
			colorFactor[2] = colorSetting[2]
			colorFactor[3] = 1.0
		}
	}

	doc.Materials = append(doc.Materials, &gltf.Material{
		Name: matName,
		PBRMetallicRoughness: &gltf.PBRMetallicRoughness{
			BaseColorTexture:         baseColorTexture,
			MetallicRoughnessTexture: metallicRoughnessTexture,
		},
		EmissiveTexture:  emissiveTexture,
		EmissiveFactor:   emissiveFactor,
		NormalTexture:    normalTexture,
		OcclusionTexture: occlusionTexture,
		Extras:           materialSettingsAndTextures,
		AlphaMode:        alphaMode,
		AlphaCutoff:      &alphaCutoff,
		DoubleSided:      doubleSided,
	})
	if baseColorTexture == nil && colorFactor[3] != 0 {
		doc.Materials[len(doc.Materials)-1].PBRMetallicRoughness.BaseColorFactor = &colorFactor
	}
	if strings.Contains(matName, "gizmo") {
		if !slices.Contains(doc.ExtensionsUsed, "KHR_materials_unlit") {
			doc.ExtensionsUsed = append(doc.ExtensionsUsed, "KHR_materials_unlit")
		}
		if doc.Materials[len(doc.Materials)-1].Extensions == nil {
			doc.Materials[len(doc.Materials)-1].Extensions = make(map[string]interface{})
		}
		doc.Materials[len(doc.Materials)-1].Extensions["KHR_materials_unlit"] = map[string]any{}
		doc.Materials[len(doc.Materials)-1].DoubleSided = true
	}
	if strings.Contains(matName, "transparent") {
		doc.Materials[len(doc.Materials)-1].AlphaMode = gltf.AlphaMask
		doc.Materials[len(doc.Materials)-1].AlphaCutoff = gltf.Float(1.0)
		doc.Materials[len(doc.Materials)-1].PBRMetallicRoughness.BaseColorFactor = &[4]float32{0.0, 0.0, 0.0, 0.0}
	}
	if coatTexture != nil {
		clearcoat := make(map[string]interface{})
		clearcoat["clearcoatTexture"] = coatTexture
		clearcoat["clearcoatRoughnessTexture"] = coatTexture
		clearcoat["clearcoatNormalTexture"] = normalTexture
		if doc.Materials[len(doc.Materials)-1].Extensions == nil {
			doc.Materials[len(doc.Materials)-1].Extensions = make(map[string]interface{})
		}
		doc.Materials[len(doc.Materials)-1].Extensions["KHR_materials_clearcoat"] = clearcoat
	}
	if emissiveStrength != 1.0 {
		if doc.Materials[len(doc.Materials)-1].Extensions == nil {
			doc.Materials[len(doc.Materials)-1].Extensions = make(map[string]interface{})
		}
		strength := make(map[string]interface{})
		if emissiveStrength > 1.0 {
			strength["emissiveStrength"] = emissiveStrength
		} else if emissiveStrength != 0.0 {
			strength["emissiveStrength"] = 1.0 / emissiveStrength
		}
		if !slices.Contains(doc.ExtensionsUsed, "KHR_materials_emissive_strength") {
			doc.ExtensionsUsed = append(doc.ExtensionsUsed, "KHR_materials_emissive_strength")
		}
		doc.Materials[len(doc.Materials)-1].Extensions["KHR_materials_emissive_strength"] = strength
	}
	if len(mat.Textures) == 0 && len(mat.Settings) != 0 {
		baseColor, baseOk := mat.Settings[stingray.Sum("base_color").Thin()]
		if baseOk {
			metalRoughness := &gltf.PBRMetallicRoughness{
				BaseColorFactor: &[4]float32{
					baseColor[0],
					baseColor[1],
					baseColor[2],
					1.0,
				},
			}
			doc.Materials[len(doc.Materials)-1].PBRMetallicRoughness = metalRoughness
		}
		emissiveIntensity, ok := mat.Settings[stingray.Sum("emissive_intensity").Thin()]
		if ok && baseOk && emissiveIntensity[0] != 0 {
			doc.Materials[len(doc.Materials)-1].EmissiveFactor[0] = baseColor[0]
			doc.Materials[len(doc.Materials)-1].EmissiveFactor[1] = baseColor[1]
			doc.Materials[len(doc.Materials)-1].EmissiveFactor[2] = baseColor[2]
			if doc.Materials[len(doc.Materials)-1].Extensions == nil {
				doc.Materials[len(doc.Materials)-1].Extensions = make(map[string]interface{})
			}
			strength := make(map[string]interface{})
			if emissiveIntensity[0] > 1.0 {
				strength["emissiveStrength"] = emissiveIntensity[0]
			} else if emissiveIntensity[0] != 0.0 {
				strength["emissiveStrength"] = 1.0 / emissiveIntensity[0]
			}
			if !slices.Contains(doc.ExtensionsUsed, "KHR_materials_emissive_strength") {
				doc.ExtensionsUsed = append(doc.ExtensionsUsed, "KHR_materials_emissive_strength")
			}
			doc.Materials[len(doc.Materials)-1].Extensions["KHR_materials_emissive_strength"] = strength
		}
	}
	if len(mat.Settings) != 0 {
		roughnessSetting, ok := mat.Settings[stingray.Sum("roughness").Thin()]
		if metallicRoughnessTexture == nil && ok {
			doc.Materials[len(doc.Materials)-1].PBRMetallicRoughness.RoughnessFactor = gltf.Float(roughnessSetting[0])
		}
		uvOffset, containsOffset := mat.Settings[stingray.Sum("uv_offset").Thin()]
		uvScale, containsScale := mat.Settings[stingray.Sum("uv_scale").Thin()]
		textureTile, containsTile := mat.Settings[stingray.Sum("texture_tile").Thin()]
		mat := doc.Materials[len(doc.Materials)-1]
		if containsOffset || containsScale || containsTile {
			if !slices.Contains(doc.ExtensionsUsed, "KHR_texture_transform") {
				doc.ExtensionsUsed = append(doc.ExtensionsUsed, "KHR_texture_transform")
			}
		}
		if !containsOffset {
			uvOffset = []float32{0, 0}
		}
		if !containsScale && !containsTile {
			uvScale = []float32{1, 1}
		} else if containsTile {
			uvScale = []float32{textureTile[0], textureTile[0]}
		}
		extensions := make(gltf.Extensions)
		textureTransform := map[string]any{
			"offset": uvOffset[:2],
			"scale":  uvScale[:2],
		}
		extensions["KHR_texture_transform"] = textureTransform
		if containsOffset || containsScale || containsTile {
			if mat.EmissiveTexture != nil {
				mat.EmissiveTexture.Extensions = extensions
			}
			if mat.PBRMetallicRoughness != nil && mat.PBRMetallicRoughness.BaseColorTexture != nil {
				mat.PBRMetallicRoughness.BaseColorTexture.Extensions = extensions
			}
			if mat.PBRMetallicRoughness != nil && mat.PBRMetallicRoughness.MetallicRoughnessTexture != nil {
				mat.PBRMetallicRoughness.MetallicRoughnessTexture.Extensions = extensions
			}
			if mat.NormalTexture != nil {
				mat.NormalTexture.Extensions = extensions
			}
			if mat.OcclusionTexture != nil {
				mat.OcclusionTexture.Extensions = extensions
			}
		}
	}
	return uint32(len(doc.Materials) - 1), nil
}

// Uses ctx.Config().Material.Format as format! Add an extra parameter for
// format if this is made public!
func convertOpts(ctx *extractor.Context, imgOpts *ImageOptions, gltfDoc *gltf.Document) error {
	cfg := ctx.Config()

	fMain, err := ctx.Open(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}

	mat, err := material.LoadMain(fMain)
	if err != nil {
		return err
	}

	doc := extractor.GetDocument(ctx, gltfDoc)

	positions := [][3]float32{
		{-1.0, 0.0, -1.0},
		{1.0, 0.0, -1.0},
		{1.0, 0.0, 1.0},
		{-1.0, 0.0, 1.0},
	}

	uvCoords := [][2]float32{
		{0.0, 0.0},
		{1.0, 0.0},
		{1.0, 1.0},
		{0.0, 1.0},
	}

	indices := []uint32{
		2, 1, 0,
		0, 3, 2,
	}

	if len(doc.Accessors) < 1 {
		modeler.WriteIndices(doc, indices)
	}

	if len(doc.Accessors) < 2 {
		modeler.WritePosition(doc, positions)
	}

	if len(doc.Accessors) < 3 {
		modeler.WriteTextureCoord(doc, uvCoords)
	}

	if gltfDoc != nil && len(mat.Textures) == 0 {
		return nil
	}

	_, containsIdMasks := mat.Textures[stingray.Sum("id_masks_array").Thin()]
	if gltfDoc != nil && cfg.Unit.AccurateOnly && !containsIdMasks {
		return nil
	}

	matIdx, err := AddMaterial(ctx, mat, doc, imgOpts, stingray.Sum("default").Thin(), ctx.FileID().Name.String(), nil)
	if err != nil {
		return err
	}

	// If we're writing a combined document and this material has no textures, skip it
	if gltfDoc != nil {
		if extras, ok := doc.Materials[matIdx].Extras.(map[string]uint32); ok {
			if len(extras) == 0 {
				return nil
			}
		} else {
			// Couldn't convert extras to a map, so it doesn't have any entries?
			return nil
		}
	}

	primitive := &gltf.Primitive{
		Indices: gltf.Index(0),
		Attributes: map[string]uint32{
			gltf.POSITION:   1,
			gltf.TEXCOORD_0: 2,
			// gltf.JOINTS_0:   modeler.WriteJoints(doc, boneIndices),
			// gltf.WEIGHTS_0:  modeler.WriteWeights(doc, boneWeights),
		},
		Material: &matIdx,
	}

	doc.Meshes = append(doc.Meshes, &gltf.Mesh{
		Name: ctx.FileID().Name.String(),
		Primitives: []*gltf.Primitive{
			primitive,
		},
	})
	spiral := func(n int) (int, int) {
		// Ulam spiral
		K := math.Ceil(0.5 * (math.Sqrt(float64(n)) - 1))
		d := math.Pow((2*K+1), 2.0) - float64(n)
		if 0 <= d && d <= (2*K+1) {
			return int(-K), int(K + 1 - d)
		} else if d <= (4*K + 1) {
			return int(-3*K - 1 + d), int(-K)
		} else if d <= (6*K + 1) {
			return int(K), int(-5*K - 1 + d)
		} else {
			return int(7*K + 1 - d), int(K)
		}
	}
	y, x := spiral(len(doc.Nodes))
	doc.Nodes = append(doc.Nodes, &gltf.Node{
		Name:        ctx.FileID().Name.String() + " Visualizer",
		Mesh:        gltf.Index(uint32(len(doc.Meshes) - 1)),
		Translation: [3]float32{float32(2 * x), 0.0, float32(2 * y)},
	})
	doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, uint32(len(doc.Nodes)-1))

	if gltfDoc == nil {
		err := extractor.SaveDocument(ctx, doc, "material", cfg.Material.Format)
		if err != nil {
			return err
		}
	}
	return nil
}

func GetImageOpts(ctx *extractor.Context) (*ImageOptions, error) {
	cfg := ctx.Config()

	var opts ImageOptions
	opts.Jpeg = cfg.Unit.ImageFormat == "jpeg"
	opts.JpegQuality = cfg.Unit.JpegQuality
	switch cfg.Unit.PngCompression {
	case "default":
		opts.PngCompression = png.DefaultCompression
	case "none":
		opts.PngCompression = png.NoCompression
	case "fast":
		opts.PngCompression = png.BestSpeed
	case "best":
		opts.PngCompression = png.BestCompression
	}
	return &opts, nil
}

func Convert(currDoc *gltf.Document) func(ctx *extractor.Context) error {
	return func(ctx *extractor.Context) error {
		opts, err := GetImageOpts(ctx)
		if err != nil {
			return err
		}
		return convertOpts(ctx, opts, currDoc)
	}
}

// Uses ctx.Config().Material.TexturesFormat as format for individual textures!
// Add an extra parameter for format when this is used by another extractor.
func ConvertToFolder(ctx *extractor.Context) error {
	cfg := ctx.Config()

	fMain, err := ctx.Open(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}

	mat, err := material.LoadMain(fMain)
	if err != nil {
		return err
	}

	for _, texture := range mat.Textures {
		id := stingray.NewFileID(texture, stingray.Sum("texture"))
		var data []byte
		var err error
		if cfg.Material.TexturesFormat == "dds" {
			data, err = extr_texture.ExtractDDSData(ctx, id)
		} else {
			data, err = extr_texture.ConvertToPNGData(ctx, id)
		}
		if err != nil {
			ctx.Warnf("read %v.texture: %w", ctx.LookupHash(texture), err)
			continue
		}

		texName, ok := ctx.Hashes()[texture]
		if ok {
			// textures are usually in the format
			// [...]/textures/[texName]
			if idx := strings.Index(texName, "/textures/"); idx != -1 {
				texName = texName[idx+len("/textures/"):]
			}
		} else {
			texName = texture.String()
		}

		out, err := ctx.CreateFile(filepath.Join(".dir", texName+"."+cfg.Material.TexturesFormat))
		if err != nil {
			return err
		}
		defer out.Close()

		_, err = out.Write(data)
		if err != nil {
			return err
		}
	}

	if cfg.Material.ShaderFormat == "none" {
		return nil
	}

	var fGpu io.ReadSeeker
	fileID := ctx.FileID()
	if mat.BaseMaterial.Value == 0 {
		fGpu, err = ctx.Open(fileID, stingray.DataGPU)
	} else {
		fileID = stingray.NewFileID(mat.BaseMaterial, stingray.Sum("material"))
		fGpu, err = ctx.Open(fileID, stingray.DataGPU)
	}
	if err != nil {
		return err
	}

	matGpu, err := material.LoadGPU(fGpu)
	if err != nil {
		return err
	}

	for blk, shaderProgram := range matGpu.ShaderPrograms.ProgramBlocks {
		for i := range shaderProgram.Programs {

			shaders := []*material.Shader{
				shaderProgram.Programs[i].VertexShader,
				shaderProgram.Programs[i].UnknownShader1,
				shaderProgram.Programs[i].InstancedVertexShader,
				shaderProgram.Programs[i].HullShader,
				shaderProgram.Programs[i].UnknownShader2,
				shaderProgram.Programs[i].PixelShader,
			}
			for j := range shaderProgram.Headers[i].Stages {
				stageMask := material.ShaderStageMask(1 << j)
				if stageMask&shaderProgram.Headers[i].StageMask == material.ShaderStage_None && shaders[j] == nil {
					continue
				}
				suffixArray, err := stageMask.Suffix()
				if err != nil {
					return err
				}

				programFolder := fmt.Sprintf("program-%v-%v", blk, i)
				if len(shaderProgram.Programs) == 1 {
					programFolder = fmt.Sprintf("program-%v", blk)
				}

				if stageMask == material.ShaderStage_Tessellation && shaderProgram.Programs[i].DomainShader != nil {
					name := ctx.LookupThinHash(shaderProgram.Programs[i].DomainShader.Name)
					out, err := ctx.CreateFile(filepath.Join(".dir", "shaders", programFolder, name+"."+cfg.Material.ShaderFormat+"."+suffixArray[0]+"e"))
					if err != nil {
						return err
					}
					defer out.Close()

					var data []uint8
					if cfg.Material.ShaderFormat == "glsl" {
						// defer func() {
						// 	if r := recover(); r != nil {
						// 		ctx.Warnf("shader %v.%v failed to extract: %v (skipped)", name, cfg.Material.ShaderFormat+"."+suffixArray[0]+"e", r)
						// 	}
						// }()
						glslCode := shaderProgram.Programs[i].DomainShader.ToGLSL()
						data = []uint8(glslCode)
					} else {
						data, err = shaderProgram.Programs[i].DomainShader.Serialize()
						if err != nil {
							return err
						}
					}
					_, err = out.Write(data)
					if err != nil {
						return err
					}
					suffixArray[0] = suffixArray[0] + "c"
				}

				suffix := cfg.Material.ShaderFormat + "." + suffixArray[0]
				if len(suffixArray) > 1 {
					suffix = suffixArray[0] + "." + cfg.Material.ShaderFormat + "." + suffixArray[1]
				}

				if shaders[j] == nil {
					continue
				}

				name := ctx.LookupThinHash(shaders[j].Name)

				out, err := ctx.CreateFile(filepath.Join(".dir", "shaders", programFolder, name+"."+suffix))
				if err != nil {
					return err
				}
				defer out.Close()

				var data []uint8
				if cfg.Material.ShaderFormat == "glsl" {
					// defer func() {
					// 	if r := recover(); r != nil {
					// 		ctx.Warnf("shader %v.%v failed to extract: %v (skipped)", name, suffix, r)
					// 	}
					// }()
					glslCode := shaders[j].ToGLSL()
					data = []uint8(glslCode)
				} else {
					data, err = shaders[j].Serialize()
					if err != nil {
						return err
					}
				}

				_, err = out.Write(data)
				if err != nil {
					return err
				}
			}
		}
	}

	return nil
}
