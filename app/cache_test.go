package app

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCalcDataStructureHash(t *testing.T) {
	r := require.New(t)

	type Foo struct {
		X int
	}
	type Bar struct {
		X int
	}

	r.Equal(structHash[int](), structHash[int]())
	r.Equal(structHash[struct{ X int }](), structHash[struct{ X int }]())
	r.Equal(structHash[CacheData](), structHash[CacheData]())
	r.Equal(structHash[[]int](), structHash[[]int]())
	r.Equal(structHash[struct{ X Foo }](), structHash[struct{ X Bar }]())
	r.Equal(structHash[struct{ X *Foo }](), structHash[struct{ X *Bar }]())

	r.NotEqual(structHash[struct{ X int }](), structHash[struct{ Y int }]())
	r.NotEqual(structHash[struct{ X string }](), structHash[struct{ X int }]())
	r.NotEqual(structHash[struct{ X complex64 }](), structHash[struct{ X complex128 }]())
	r.NotEqual(structHash[[]int](), structHash[[5]int]())
	r.NotEqual(structHash[[4]int](), structHash[[5]int]())
	r.NotEqual(structHash[struct{ X [1]int }](), structHash[struct{ X []int }]())
	r.NotEqual(structHash[struct {
		X int `json:"X"`
	}](), structHash[struct {
		X int `json:"Y"`
	}]())
	r.NotEqual(structHash[struct{ Foo }](), structHash[struct{ Foo Bar }]())
	r.NotEqual(structHash[struct{ *Foo }](), structHash[struct{ Foo }]())
}
