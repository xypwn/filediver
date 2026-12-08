package enum

type SubRegionOverrideType uint8

const (
	SubRegionOverrideType_None SubRegionOverrideType = iota
	SubRegionOverrideType_Value_1_Len_33
	SubRegionOverrideType_Value_2_Len_33
	SubRegionOverrideType_Value_3_Len_43
	SubRegionOverrideType_Value_4_Len_43
	SubRegionOverrideType_Value_5_Len_43
	SubRegionOverrideType_Value_6_Len_43
	SubRegionOverrideType_Value_7_Len_43
	SubRegionOverrideType_Value_8_Len_43
	SubRegionOverrideType_Value_9_Len_43
	SubRegionOverrideType_Value_10_Len_43
	SubRegionOverrideType_Value_11_Len_43
	SubRegionOverrideType_Value_12_Len_43
	SubRegionOverrideType_Value_13_Len_49
	SubRegionOverrideType_Value_14_Len_49
	SubRegionOverrideType_Value_15_Len_49
	SubRegionOverrideType_Value_16_Len_49
	SubRegionOverrideType_Value_17_Len_49
	SubRegionOverrideType_Value_18_Len_33
	SubRegionOverrideType_Value_19_Len_41
	SubRegionOverrideType_Count
)

func (p SubRegionOverrideType) MarshalText() ([]byte, error) {
	return []byte(p.String()), nil
}

//go:generate go run golang.org/x/tools/cmd/stringer -type=SubRegionOverrideType
