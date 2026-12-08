package enum

type GenerationVariationType uint32

const (
	GenerationVariationType_None GenerationVariationType = iota
	GenerationVariationType_Value_1_Len_30
	GenerationVariationType_Value_2_Len_30
	GenerationVariationType_Value_3_Len_28
	GenerationVariationType_Value_4_Len_29
	GenerationVariationType_Value_5_Len_37
	GenerationVariationType_Value_6_Len_31
	GenerationVariationType_Value_7_Len_31
	GenerationVariationType_Value_8_Len_31
	GenerationVariationType_Value_9_Len_31
	GenerationVariationType_Count
)

func (p GenerationVariationType) MarshalText() ([]byte, error) {
	return []byte(p.String()), nil
}

//go:generate go run golang.org/x/tools/cmd/stringer -type=GenerationVariationType
