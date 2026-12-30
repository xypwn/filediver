#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec3 fragPosition;
in vec2 fragUV0;
in vec2 fragUV1;
in vec2 fragUV2;
in mat3 dbg_fragTBN;
in mat3 dbg_fragITBN;

uniform sampler2D decal_sheet;
uniform sampler2DArray composite_array;
uniform sampler2DArray customization_camo_tiler_array;
uniform sampler2DArray customization_material_detail_tiler_array;
uniform sampler2D base_data;
uniform sampler2D cape_gradient;
uniform sampler2D cape_tear;
uniform sampler2D material_lut;
uniform sampler2D cape_lut;
uniform sampler2D cape_scalar_fields;

layout(shared, binding = 0) uniform LutSettingsBlock {
    uint seed;
    bool use_decals;
    bool transparent_lut;
    float damage_mask_selector;
    float detail_tile_factor_mult;
    float decal_id;
    float decal_id_offset_x;
    float decal_id_offset_y;
    float decal_size_x;
    float decal_size_y;
    float decal_lut_id;
    float decal_lut_size_x;
    float decal_lut_size_y;
    float decal_normal_intentity;
    float decal_normal_offset;
    vec2 decal_scalarfield_end;
    float decal_alpha_offset;
    float decal_alpha_sharpness;
    float decal_channel_selection;
    float use_decal_rgb_channels;
    float underlying_normal_behind_decal_opacity;
};

layout(shared, binding = 1) uniform CapeSettingsBlock {
    float tear_amount;
    uint debug;
    uint cape_lut_idx;
    uint material_lut_idx;
};

vec3 rowColors[8] = {
    {0, 0, 0},
    {1, 0, 0},
    {0, 1, 0},
    {0, 0, 1},
    {1, 1, 0},
    {1, 0, 1},
    {0, 1, 1},
    {1, 1, 1},
};

uint getMaterialLutRow(uint default_channel, uint channel_limit, vec4 scalar_fields, out float signed_distance) {
    mat4 identity = mat4(1.0);
    uint channel = 0;
    signed_distance = 0.0;

    while(channel < channel_limit) {
        float result_distance = dot(scalar_fields, identity[channel]);
        if (result_distance >= 0.496) {
            signed_distance = clamp((result_distance - 0.496) / 0.504, 0.0, 1.0);
            return channel + 1;
        }
        channel = channel + 1;

    }
    return default_channel;
}

float cape_distance(float signed_distance, vec4 cape_sample) {
    float result_distance = clamp((abs(signed_distance - cape_sample.x) - cape_sample.z) * cape_sample.y, 0.0, 1.0);
    return mix(1.0, result_distance, cape_sample.w);
}

/**
    vec4 control_0,
    vec4 control_1,
    vec4 control_2,
    float detail_roughness,
    float detail_intensity,
    inout float combined_decal_mix,
    inout vec3 base_color,
    inout float detail_metallic,
    inout float detail_lut_9,
    inout float detail_specular,
    inout vec3 normal_modified
 */
void cape_decals(vec4 control_0, vec4 control_1, vec4 control_2, float detail_roughness, float detail_intensity, inout float combined_decal_mix, inout vec3 base_color, inout float detail_metallic, inout float detail_lut_9, inout float detail_specular, inout vec3 normal_modified) {
    vec3 trig_vals = vec3(0.0, cos(control_1.z), sin(control_1.z));
    trig_vals.x = -trig_vals.z;

    vec2 decal_center = control_0.xy - 0.5 * control_0.zw;
    vec2 decal_uvs = fragUV2 - decal_center;
    vec2 decal_scaling = max(control_0.zw, vec2(0.0001));
    decal_uvs = decal_uvs / decal_scaling;
    vec2 decal_area = (decal_uvs - 0.5) * control_0.zw;
    decal_area = vec2(dot(decal_area, trig_vals.yz), dot(decal_area, trig_vals.xy)) / decal_scaling;

    if (abs(decal_area.x) < 0.5 && abs(decal_area.y) < 0.5) {
        decal_uvs = (2.0 * decal_uvs - 1.0) * control_0.zw;
        float align_yz = dot(decal_uvs, trig_vals.yz);
        float align_xy = dot(decal_uvs, trig_vals.xy);
        if (control_1.w < 0.0) {
            decal_uvs.x = -align_xy;
            decal_uvs.y = align_yz;
        } else {
            decal_uvs.x = align_yz;
            decal_uvs.y = align_xy;
        }

        decal_uvs = decal_uvs / max(abs(control_1.w), 0.0001);
        if (control_2.y < 0.0) {
            decal_uvs.x = -decal_uvs.x;
        }
        decal_uvs = decal_uvs + control_1.xy;
        float decal_mix = abs(control_2.y);

        if (abs(decal_uvs.x) < 1.0 && abs(decal_uvs.y) < 1.0) {
            decal_uvs = decal_uvs * 0.5 + 0.5;
            vec2 decal_sheet_size = max(vec2(textureSize(decal_sheet, 0)), vec2(1.0));
            float rounded_decal_id = max(floor(decal_id + 0.5), 0.0);

            vec2 decal_sheet_pixel = decal_uvs * decal_sheet_size;
            vec2 decal_size = max(vec2(decal_size_x, decal_size_y), vec2(1.0));
            vec2 decal_id_uvs = vec2(decal_id_offset_x, -decal_id_offset_y) * rounded_decal_id + decal_sheet_pixel;
            decal_id_uvs = decal_id_uvs / decal_sheet_size;

            vec2 decal_lut_uvs = vec2(decal_lut_size_x, decal_lut_size_y);
            if (decal_lut_size_x > 1.0 || decal_lut_size_y > 1.0) {
                decal_lut_uvs = decal_lut_uvs / decal_sheet_size;
            }
            decal_lut_uvs = min(max(1.0 / decal_sheet_size, decal_lut_uvs), vec2(1.0));
            vec2 inv_decal_lut_uvs = 1.0 - decal_lut_uvs;
            decal_lut_uvs = decal_lut_uvs * vec2(1.0 / 6.0, 1.0 / 3.0);

            float rounded_decal_lut_id = clamp(floor(decal_lut_id + 0.5), 0.0, 5.0);

            vec4 decal_sample = texture(decal_sheet, decal_uvs);
            if (decal_sheet_pixel.x < decal_size.x && decal_sheet_pixel.y < decal_size.y) {
                decal_sample = texture(decal_sheet, decal_id_uvs);
                if (use_decal_rgb_channels > 0.5) {
                    float channel = decal_sample.x;
                    if (decal_channel_selection == 1.0) {
                        channel = decal_sample.y;
                    }
                    if (decal_channel_selection == 2.0) {
                        channel = decal_sample.z;
                    }

                    vec2 base_lut_uvs = vec2(rounded_decal_id + 0.5, 0.5);
                    vec2 lut_uvs = base_lut_uvs * decal_lut_uvs + inv_decal_lut_uvs;
                    vec3 decal_sample_1 = texture(decal_sheet, lut_uvs).xyz;
                    base_lut_uvs.y = 1.5;
                    lut_uvs = base_lut_uvs * decal_lut_uvs + inv_decal_lut_uvs;
                    vec3 decal_sample_2 = texture(decal_sheet, lut_uvs).xyz;
                    base_lut_uvs.y = 2.5;
                    lut_uvs = base_lut_uvs * decal_lut_uvs + inv_decal_lut_uvs;
                    vec3 decal_sample_3 = texture(decal_sheet, lut_uvs).xyz;

                    decal_sample.xyz = (channel >= (2.0/3.0)) ? decal_sample_2 : vec3(0);
                    decal_sample.xyz += (channel < (2.0/3.0) && channel >= (1.0/3.0)) ? decal_sample_1 : vec3(0);
                    decal_sample.xyz += (channel < (1.0/3.0)) ? decal_sample_3 : vec3(0);
                }
            }

            decal_mix = decal_mix * clamp(decal_sample.w - (detail_roughness * (1.0 - control_2.x)), 0.0, 1.0);
            combined_decal_mix = combined_decal_mix * pow(1.0 - (decal_sample.w * control_2.x * decal_mix), 2.0);

            // x * (1-a) + y * a
            // x - ax + ay
            // x + a * (-x + y)
            base_color.xyz = mix(base_color.xyz, decal_sample.xyz, decal_mix);
            detail_metallic = detail_metallic * (1.0 - (decal_mix * control_2.x));
            float lut_9_mix = control_2.x * clamp(decal_mix - (detail_intensity * (1.0 - control_2.x)), 0.0, 1.0);
            detail_lut_9 = mix(detail_lut_9, 0.4, lut_9_mix);
            detail_specular = mix(detail_specular, 0.5, decal_mix);
            normal_modified = (1.0 - decal_mix * (control_2.x * control_2.x)) * normal_modified;
        }
    }
}

void main() {
    float tear = texture(cape_tear, fragUV0).x;
    vec4 scalar_fields = texture(cape_scalar_fields, fragUV0);

    float torn = min(mix(1.0, tear, tear_amount) * 0.51, scalar_fields.w);
    if (torn < 0.5) {
        discard;
    }

    float gradient = texture(cape_gradient, fragUV0).x;
    uint material_lut_start = 4;
    uint loop_limit = 1;
    if(!gl_FrontFacing) {
        material_lut_start = 0;
        loop_limit = 3;
    }

    float signed_distance;
    uint material_lut_row = getMaterialLutRow(material_lut_start, loop_limit, scalar_fields, signed_distance);

    vec4 cape_lut_00 = texelFetch(cape_lut, ivec2(0, material_lut_row), 0);
    vec4 cape_lut_01 = texelFetch(cape_lut, ivec2(1, material_lut_row), 0);
    vec4 cape_lut_02 = texelFetch(cape_lut, ivec2(2, material_lut_row), 0);
    vec4 cape_lut_03 = texelFetch(cape_lut, ivec2(3, material_lut_row), 0);
    vec4 cape_lut_04 = texelFetch(cape_lut, ivec2(4, material_lut_row), 0);
    vec4 cape_lut_05 = texelFetch(cape_lut, ivec2(5, material_lut_row), 0);
    vec4 cape_lut_06 = texelFetch(cape_lut, ivec2(6, material_lut_row), 0);
    vec4 cape_lut_07 = texelFetch(cape_lut, ivec2(7, material_lut_row), 0);
    vec4 cape_lut_08 = texelFetch(cape_lut, ivec2(8, material_lut_row), 0);
    vec4 cape_lut_09 = texelFetch(cape_lut, ivec2(9, material_lut_row), 0);
    vec4 cape_lut_10 = texelFetch(cape_lut, ivec2(10, material_lut_row), 0);
    vec4 cape_lut_11 = texelFetch(cape_lut, ivec2(11, material_lut_row), 0);
    vec4 cape_lut_12 = texelFetch(cape_lut, ivec2(12, material_lut_row), 0);
    vec4 cape_lut_13 = texelFetch(cape_lut, ivec2(13, material_lut_row), 0);
    vec4 cape_lut_14 = texelFetch(cape_lut, ivec2(14, material_lut_row), 0);
    vec4 cape_lut_15 = texelFetch(cape_lut, ivec2(15, material_lut_row), 0);

    vec4 cape_lut_array[16] = {
        cape_lut_00,
        cape_lut_01,
        cape_lut_02,
        cape_lut_03,
        cape_lut_04,
        cape_lut_05,
        cape_lut_06,
        cape_lut_07,
        cape_lut_08,
        cape_lut_09,
        cape_lut_10,
        cape_lut_11,
        cape_lut_12,
        cape_lut_13,
        cape_lut_14,
        cape_lut_15,
    };

    float cape_distance_01 = cape_distance(signed_distance, cape_lut_01);
    float cape_distance_02 = cape_distance(signed_distance, cape_lut_02);
    float combined_cape_distance = cape_distance_01 * cape_distance_02;

    float cape_lut_red_combined = cape_lut_01.x - cape_lut_02.x;
    float temp_red_combined = abs(signed_distance - mix(cape_lut_02.x, cape_lut_02.x, 0.5)) - 0.33 * cape_lut_red_combined;
    temp_red_combined = 1.0 - clamp(temp_red_combined * (1.5 / cape_lut_red_combined), 0.0, 1.0);

    float red_mix_dist_sq = pow(clamp(abs(signed_distance - mix(cape_lut_02.x, cape_lut_02.x, 0.5)) * (1.5 / cape_lut_red_combined), 0.0, 1.0), 2.0);
    cape_lut_red_combined = temp_red_combined * cape_lut_00.w * (red_mix_dist_sq * 0.8 + 0.2);
    cape_lut_red_combined = cape_lut_red_combined * (cape_lut_01.w * pow(cape_distance_01, 2.0) + cape_lut_02.w * pow(cape_distance_02, 2.0));

    float cape_2d_distance_01 = cape_distance(signed_distance, cape_lut_01 * vec4(1.0, 0.33, 0.0, 1.0));
    float cape_2d_distance_02 = cape_distance(signed_distance, cape_lut_02 * vec4(1.0, 0.33, 0.0, 1.0));
    float combined_2d_cape_distance = pow(clamp(3.0 * (0.33 - cape_2d_distance_01 * cape_2d_distance_02), 0.0, 1.0), 4.0);
    float inv_combined_2d_cape_distance = 1.0 - combined_2d_cape_distance;

    cape_lut_red_combined = cape_lut_00.w * combined_2d_cape_distance * 0.15 * inv_combined_2d_cape_distance + cape_lut_red_combined;

    vec4 base_data_sample = texture(base_data, fragUV0);
    vec3 normal = vec3(base_data_sample.xy * 2.0 - 1.0, 0);
    normal.z = reconstructNormalZ(normal.xy);
    normal.x = -normal.x;
    vec3 normal_modified = normal;
    float ao = 1 - (base_data_sample.z * 0.4 + 0.6);
    float base_data_roughness = base_data_sample.w;

    vec4 base_color = texelFetch(material_lut, ivec2(0, material_lut_row), 0);
    vec4 detail_layer = texelFetch(material_lut, ivec2(1, material_lut_row), 0);
    vec4 lut_2 = texelFetch(material_lut, ivec2(2, material_lut_row), 0);
    vec4 lut_3 = texelFetch(material_lut, ivec2(3, material_lut_row), 0);
    vec4 lut_4 = texelFetch(material_lut, ivec2(4, material_lut_row), 0);
    vec4 lut_5 = texelFetch(material_lut, ivec2(5, material_lut_row), 0);
    vec4 lut_6 = texelFetch(material_lut, ivec2(6, material_lut_row), 0);
    vec4 metallic_detail_controls = texelFetch(material_lut, ivec2(7, material_lut_row), 0);
    vec4 specular_detail_controls = texelFetch(material_lut, ivec2(8, material_lut_row), 0);
    vec4 lut_9 = texelFetch(material_lut, ivec2(9, material_lut_row), 0);
    vec4 lut_10 = texelFetch(material_lut, ivec2(10, material_lut_row), 0);
    vec4 lut_11 = texelFetch(material_lut, ivec2(11, material_lut_row), 0);
    vec4 lut_13 = texelFetch(material_lut, ivec2(13, material_lut_row), 0);
    float roughness = lut_10.x;
    vec4 camo_controls = texelFetch(material_lut, ivec2(21, material_lut_row), 0);
    vec4 detail_tiling = texelFetch(material_lut, ivec2(22, material_lut_row), 0);

    vec4 debug_material_lut = texelFetch(material_lut, ivec2(material_lut_idx, material_lut_row), 0);

    // overwritten by composite_array, if used
    vec4 material_detailing_xy = vec4(0);

    vec4 material_detailing_zw = vec4(0);
    vec4 material_detail_sample = vec4(0);

    material_detailing_xy.z = clamp(cape_lut_red_combined + (base_data_roughness - 0.5), -0.5, 0.5);
    material_detailing_xy.w = ao;

    // r12.w
    float detail_normal_2_alignment;
    vec4 material_detail_sample_2 = vec4(0);
    uvec2 random_detail_offset = uvec2(seed, seed >> 9);
    uvec2 bitmask = (((uvec2(1) << uvec2(23)) - uvec2(1)) << uvec2(0)) & 0xffffffff;
    random_detail_offset = (random_detail_offset & bitmask.xy) | (uvec2(0x3f800000) & ~bitmask.xy);
    vec2 detail_offset = uintBitsToFloat(random_detail_offset) - 1;

    vec2 temp_detailing_zw = vec2(0.0);
    uint material_detail_len = textureSize(customization_material_detail_tiler_array, 0).z;
    if (base_color.w <= 3.0) {
        float detail_scaling = detail_tiling.x * detail_tile_factor_mult;
        vec3 detail_uvs = vec3(fragUV1 * detail_scaling + detail_offset, float(uint(detail_layer.x) % material_detail_len));
        material_detail_sample = texture(customization_material_detail_tiler_array, detail_uvs) - 0.5;
        material_detailing_xy.xy = material_detail_sample.zw;
        temp_detailing_zw = material_detail_sample.xy * vec2(-1, 1);
    }

    lut_10.z = 0.0;
    detail_normal_2_alignment = 0.0;

    if (base_color.w == 4.0) {
        vec3 composite_uvs = vec3(detail_tiling.x * detail_tile_factor_mult * 4.0 * fragUV1, float(uint(detail_layer.x) % material_detail_len /*not composite length, yes*/));
        vec3 composite_sample = texture(composite_array, composite_uvs).xyz;
        material_detailing_xy.x = composite_sample.z - 0.5;
        material_detailing_zw.x = -(composite_sample.x - 0.5);
        material_detailing_zw.yzw = composite_sample.yxz - 0.5;
        material_detailing_xy.y = 0.0;
    } else {
        material_detailing_zw.xy = temp_detailing_zw.xy;
    }

    vec4 scaled_lut_4 = vec4(lut_4.xy * max(material_detailing_xy.z * lut_4.z, 0.0) * 4, 0.0, 0.0);
    lut_4 = lut_4 + scaled_lut_4;
    //material_detailing_xy.zw = base_data_sample.wz * vec2(1, -0.4) + vec2(-0.5, 0.4);
    // r15.z
    float detail_roughness = clamp(dot(lut_4, material_detailing_xy) + detail_layer.w, 0.0, 1.0);

    vec4 scaled_lut_3 = vec4(lut_3.xy * max(material_detailing_xy.z * lut_3.z, 0.0) * 4, 0.0, 0.0);
    lut_3 = lut_3 + scaled_lut_3;
    vec4 modified_material_detailing = material_detailing_xy;
    float temp_r15w = clamp(material_detailing_xy.y + 0.5, 0.0, 1.0);
    modified_material_detailing.w = ao * (ao * (1 - temp_r15w) + temp_r15w);
    // r15.w
    float detail_intensity = clamp(dot(lut_3, modified_material_detailing) + detail_layer.z, 0.0, 1.0);

    float orig_gradient = gradient;
    if (cape_lut_03.w < 0.0) {
        gradient = 1.0 - gradient;
    }

    gradient = abs(cape_lut_03.w) * clamp(cape_lut_06.w * (gradient - cape_lut_06.z), 0.0, 1.0);

    detail_roughness = clamp((detail_roughness * gradient * (cape_lut_09.z - 1.0) + detail_roughness), 0.0, 1.0);

    vec4 scaled_metallic_detail_controls = vec4(metallic_detail_controls.xy * max(material_detailing_xy.z * metallic_detail_controls.z, 0.0) * 4, 0.0, 0.0);
    metallic_detail_controls = metallic_detail_controls + scaled_metallic_detail_controls;
    // r15.x
    float detail_metallic = clamp(lut_6.w + dot(metallic_detail_controls, material_detailing_xy), 0.0, 1.0);

    vec3 scaled_specular_detail_controls = vec3(specular_detail_controls.xy * max(material_detailing_xy.z * specular_detail_controls.z, 0.0) * 4, 0.0);
    scaled_specular_detail_controls = scaled_specular_detail_controls + specular_detail_controls.xyz;
    // r15.y
    float detail_specular = clamp(specular_detail_controls.w + dot(scaled_specular_detail_controls, material_detailing_xy.xyz), 0.0, 1.0);

    vec4 scaled_lut_9 = vec4(lut_9.xy * max(material_detailing_xy.z * lut_9.z, 0.0) * 4, 0.0, 0.0);
    scaled_lut_9 = scaled_lut_9 + lut_9;
    // r15.y
    float detail_lut_9 = clamp(lut_10.x + dot(scaled_lut_9, vec4(material_detailing_xy.xy, max(material_detailing_xy.z, 0.0), max(-material_detailing_xy.z, 0.0))), 0.0, 1.0);

    base_color.xyz = mix(base_color.xyz, cape_lut_03.xyz, gradient);

    float combined_details = mix(mix(1.0, lut_2.w, detail_intensity), lut_5.w, detail_roughness);
    vec2 temp_detailing;
    if (base_color.w <= 3.0) {
        temp_detailing = temp_detailing_zw.xy + temp_detailing_zw.xy;
        vec2 temp_detailing_sq = temp_detailing * temp_detailing;
        float detailing_z = 1 - temp_detailing.x * temp_detailing.x - temp_detailing.y * temp_detailing.y;
        detailing_z = inversesqrt(max(max(temp_detailing_sq.x, temp_detailing_sq.y) * 0.000061, detailing_z));
        temp_detailing = temp_detailing * -detailing_z * detail_layer.y * combined_details;

        normal_modified = normalize(vec3(temp_detailing + normal_modified.xy, normal_modified.z * detailing_z));
    }

    if (base_color.w == 4.0) {
        temp_detailing = material_detailing_zw.xy * 2.0;
        vec2 temp_detailing_sq = temp_detailing * temp_detailing;
        float detailing_z = 1 - temp_detailing.x * temp_detailing.x - temp_detailing.y * temp_detailing.y;
        detailing_z = inversesqrt(max(max(temp_detailing_sq.x, temp_detailing_sq.y) * 0.000061, detailing_z));
        temp_detailing = temp_detailing * -detailing_z * detail_layer.y * combined_details;

        normal_modified = normalize(vec3(temp_detailing + normal_modified.xy, normal_modified.z * detailing_z));
    }

    vec3 camo_sample = vec3(0);
    vec4 camo_result = vec4(0);
    vec3 camo_combined_1 = vec3(0);
    float camo_mix = 0;

    if (camo_controls.w >= 0.0) {
        vec4 camo_color_1 = texelFetch(material_lut, ivec2(16, material_lut_row), 0);
        vec4 camo_color_2 = texelFetch(material_lut, ivec2(17, material_lut_row), 0);
        vec4 camo_color_3 = texelFetch(material_lut, ivec2(18, material_lut_row), 0);
        vec4 camo_color_4 = texelFetch(material_lut, ivec2(19, material_lut_row), 0);
        float camo_control_extra = texelFetch(material_lut, ivec2(20, material_lut_row), 0).w;

        vec3 camo_uvs = vec3(detail_tile_factor_mult * camo_controls.z * fragUV1, camo_controls.w);
        camo_sample = clamp((texture(customization_camo_tiler_array, camo_uvs).xyz - 0.5) * camo_controls.xxx + camo_controls.yyy, 0.0, 1.0);
        camo_result = mix(camo_color_1, camo_color_2, camo_sample.x);
        camo_result = mix(camo_result, camo_color_3, camo_sample.y);
        camo_result = mix(camo_result, camo_color_4, camo_sample.z);

        if (base_color.w != 1.0) {
            float camo_edge_wear = max((base_data_roughness - 0.5) * camo_color_4.w, 0.0) * 4;
            camo_combined_1 = vec3(camo_edge_wear * camo_color_2.w, camo_edge_wear * camo_color_3.w, 0.0);
            vec3 camo_combined_2 = vec3(camo_color_2.w, camo_color_3.w, camo_color_4.w);
            camo_combined_1 = camo_combined_1 + camo_combined_2;
            camo_mix = clamp(dot(camo_combined_1, material_detailing_xy.xyz) - camo_control_extra, 0.0, 1.0);
            base_color.xyz = mix(camo_result.xyz, base_color.xyz, camo_mix);
            detail_metallic = max(detail_metallic - (1.0 - camo_mix), 0.0);
            float camo_tiling = detail_tiling.w * (1.0 - camo_mix);
            roughness = camo_tiling * (camo_color_1.w - roughness) + roughness;
        } else {
            base_color.xyz = camo_result.xyz;
            camo_mix = 1.0;
        }
    } else {
        camo_mix = 1.0;
    }

    float combined_decal_mix = 1.0;
    if (abs(cape_lut_06.y) > 0.001) {
        cape_decals(
            cape_lut_04, cape_lut_05, cape_lut_06,
            detail_roughness, detail_intensity,
            combined_decal_mix,
            base_color.xyz,
            detail_metallic,
            detail_lut_9,
            detail_specular,
            normal_modified
        );

        bool applied_layer_3 = false;
        if (abs(cape_lut_09.y) >= 0.001) {
            cape_decals(
                cape_lut_07, cape_lut_08, cape_lut_09,
                detail_roughness, detail_intensity,
                combined_decal_mix,
                base_color.xyz,
                detail_metallic,
                detail_lut_9,
                detail_specular,
                normal_modified
            );
            applied_layer_3 = abs(cape_lut_12.y) >= 0.001;
            if (applied_layer_3) {
                cape_decals(
                    cape_lut_10, cape_lut_11, cape_lut_12,
                    detail_roughness, detail_intensity,
                    combined_decal_mix,
                    base_color.xyz,
                    detail_metallic,
                    detail_lut_9,
                    detail_specular,
                    normal_modified
                );
            }
        }

        if (!applied_layer_3 && abs(cape_lut_15.y) >= 0.001) {
            cape_decals(
                cape_lut_13, cape_lut_14, cape_lut_15,
                detail_roughness, detail_intensity,
                combined_decal_mix,
                base_color.xyz,
                detail_metallic,
                detail_lut_9,
                detail_specular,
                normal_modified
            );
        }
    }

    float decal_strength = 0.0;
    if (base_color.w == 1.0) {
        decal_strength = (1.0 - detail_intensity * combined_decal_mix) * clamp(lut_13.y, 0.0, 1.0);
    }

    base_color.xyz = mix(cape_lut_00.xyz, base_color.xyz, combined_cape_distance);
    combined_cape_distance = combined_cape_distance * 0.5 + 0.5;
    detail_intensity = detail_intensity * combined_decal_mix * combined_cape_distance;

    float cape_roughness = combined_cape_distance * detail_roughness;
    vec3 temp_color = clamp(cape_lut_03.xyz + (lut_2.xyz - base_color.xyz), 0.0, 1.0);
    temp_color = mix(lut_2.xyz, temp_color, gradient);
    base_color.xyz = mix(base_color.xyz, temp_color, detail_intensity);
    roughness = mix(detail_lut_9, detail_tiling.y, detail_intensity * detail_tiling.z);
    float camo_roughness = cape_roughness * camo_mix * combined_decal_mix;
    base_color.xyz = mix(base_color.xyz, lut_6.xyz, camo_roughness);
    cape_roughness = cape_roughness * cape_roughness * camo_mix * combined_decal_mix;
    base_color.xyz = mix(base_color.xyz, lut_5.xyz, cape_roughness);
    base_color.xyz = sRGBToIntensity(base_color.xyz);

    // lut_2.xyz = camo_roughness * (lut_6.xyz - lut_2.xyz) + lut_2.xyz;
    // camo_roughness = camo_roughness * detail_roughness;
    // lut_2.xyz = camo_roughness * (lut_5.xyz - lut_2.xyz) + lut_2.xyz;
    // lut_2.xyz = max(lut_2.xyz, vec3(0.000061));
    // bvec3 notVerySmall = lessThan(vec3(0.04045), lut_2.xyz);
    // vec3 srgb_temp = lut_2.xyz * vec3(0.947867) + vec3(0.052133);
    // srgb_temp = gamma(srgb_temp, 2.4);
    // lut_2.xyz = lut_2.xyz * vec3(0.0774);
    // vec3 temp;
    // temp.x = notVerySmall.x ? srgb_temp.x : lut_2.x;
    // temp.y = notVerySmall.y ? srgb_temp.y : lut_2.y;
    // temp.z = notVerySmall.z ? srgb_temp.z : lut_2.z;
    // lut_2.xyz = temp;

    // r17.z - 0.5
    float dirt_ao = 0.5;
    dirt_ao = clamp(dirt_ao * 2, 0.0, 1.0);
    vec3 dirty_color = base_color.xyz * dirt_ao * vec3(0.7);
    dirty_color = base_color.xyz * vec3(0.3) + dirty_color;

    float dirt_roughness = 0.7;
    vec4 weathering_special = vec4(0.5);
    float weathering_dirt_roughness = (clamp(weathering_special.z * 0.5 + (dirt_roughness - clamp(base_data_roughness - 0.5, 0.0, 1.0) * 5.0), 0.0, 1.0) - 0.5) * 5.0;
    float weathering_amount = 1.0;

    uint material = 1 << material_lut_row;
    bool damage_mask_selection = (uint(damage_mask_selector) & material) > 0;
    // r13.z (also probably only for vehicles, so...)
    float damage_weathering_amount = damage_mask_selection ? clamp(weathering_amount, 0.0, 1.0) : 0.0;

    weathering_dirt_roughness = damage_weathering_amount * min(clamp(weathering_dirt_roughness * clamp(2 * (weathering_amount - 0.5), 0.0, 1.0), 0.0, 1.0), 0.75);

    base_color.xyz = mix(base_color.xyz, dirty_color, weathering_dirt_roughness);
    detail_specular = detail_specular - weathering_dirt_roughness * detail_specular;

    roughness = clamp(weathering_dirt_roughness * (0.8 - roughness) + roughness, 0.0, 1.0);

    base_color.xyz = sRGBFromIntensity(base_color.xyz);

    normal_modified = normalize(normal_modified);

    switch (debug) {
    case 1:
        fragColor = vec4(base_color.xyz, 1.0);
        break;
    case 2:
        fragColor = vec4(normal_modified.xyz, 1.0);
        break;
    case 3:
        fragColor = vec4(vec3(roughness), 1.0);
        break;
    case 4:
        fragColor = vec4(vec3(detail_metallic), 1.0);
        break;
    case 5:
        fragColor = vec4(vec3(1.0-ao), 1.0);
        break;
    case 6:
        fragColor = vec4(vec3(gradient), 1.0);
        break;
    case 7:
        fragColor = vec4(fragUV0, 0.0, 1.0);
        break;
    case 8:
        fragColor = vec4(fragUV1, 0.0, 1.0);
        break;
    case 9:
        fragColor = vec4(fragUV2, 0.0, 1.0);
        break;
    case 10:
        fragColor = vec4(rowColors[material_lut_row], 1.0);
        break;
    case 11:
        fragColor = vec4(cape_lut_array[cape_lut_idx].xyz, 1.0);
        break;
    case 12:
        fragColor = vec4(debug_material_lut.xyz, 1.0);
        break;
    default:
        // perform basic lighting calcs
        fragColor = calculateLighting(vec4(base_color.xyz, 1.0), roughness, detail_metallic, 0.0, 1.0-ao, normal_modified, vec3(0.0), 0.0, 1.2, 1.0);
    }
}
