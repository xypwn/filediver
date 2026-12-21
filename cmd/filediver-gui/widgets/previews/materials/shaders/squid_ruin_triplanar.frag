#version 430 core

#include "utils.frag"
#include "grading.frag"
#include "triplanar.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec2 fragUV1;

in mat3 dbg_fragITBN;

layout(shared, binding = 0) uniform SquidRuinSettingsBlock {
    float base_nar_tiling; // size: 4, offset: 164
    vec3 base_noise_color; // size: 12, offset: 240
    float base_noise_color_amount; // size: 4, offset: 96
    float base_noise_color_opacity; // size: 4, offset: 36
    float base_noise_color_sharpness; // size: 4, offset: 60
    float ceramic_base_ao_intensity; // size: 4, offset: 12
    float ceramic_base_normal_intensity; // size: 4, offset: 20
    float ceramic_detail_ao_intensity; // size: 4, offset: 28
    float ceramic_detail_normal_intensity; // size: 4, offset: 128
    float ceramic_detail_tiling; // size: 4, offset: 108
    float ceramic_height_amount; // size: 4, offset: 180
    float ceramic_height_blend_distance; // size: 4, offset: 212
    float ceramic_height_pow; // size: 4, offset: 48
    float damage_amount; // size: 4, offset: 40
    float damage_base_ao_curve; // size: 4, offset: 124
    float damage_base_ao_influence; // size: 4, offset: 204
    float damage_edge_normal_intensity; // size: 4, offset: 140
    float damage_sharpness; // size: 4, offset: 100
    float dirt_ao; // size: 4, offset: 64
    float dirt_ao_sharpness; // size: 4, offset: 92
    float dirt_detail_ao; // size: 4, offset: 256
    float dirt_detail_mask; // size: 4, offset: 208
    float dirt_detail_sharpness; // size: 4, offset: 260
    float flip_ceramic_height; // size: 4, offset: 136
    float material_wetness; // size: 4, offset: 8
    vec3 noise_damage_mask_color; // size: 12, offset: 80
    float noise_damage_mask_color_amount; // size: 4, offset: 52
    float noise_damage_mask_color_opacity; // size: 4, offset: 16
    float noise_damage_mask_color_sharpness; // size: 4, offset: 120
    vec3 noise_mask_color; // size: 12, offset: 224
    float noise_mask_color_amount; // size: 4, offset: 112
    float noise_mask_color_ceramic_opacity; // size: 4, offset: 24
    float noise_mask_color_opacity; // size: 4, offset: 56
    float noise_mask_color_sharpness; // size: 4, offset: 132
    float noise_mask_tiling; // size: 4, offset: 188
    float rock_base_ao_intensity; // size: 4, offset: 152
    float rock_base_normal_intensity; // size: 4, offset: 44
    float rock_detail_ao_intensity; // size: 4, offset: 196
    float rock_detail_normal_intensity; // size: 4, offset: 156
    float rock_detail_tiling; // size: 4, offset: 104

    float bottom_dirt_value; // size: 4, offset: 32
    float top_dirt_value; // size: 4, offset: 172
    float gradient_dirt_maxheight; // size: 4, offset: 168
    float gradient_dirt_minheight; // size: 4, offset: 264
    float grading_group_id_weathering; // size: 4, offset: 116
    float snow_index0; // size: 4, offset: 192, unused
    float snow_ss_thickness; // size: 4, offset: 160, unused
    float weather_height_mask_blend_distance; // size: 4, offset: 292
    float weather_height_mask_intensity; // size: 4, offset: 288
    float weather_height_mask_pow; // size: 4, offset: 68
    float weathering_ao_amount; // size: 4, offset: 176
    float weathering_ao_cutoff; // size: 4, offset: 284
    float weathering_coverage; // size: 4, offset: 272
    float weathering_coverage_multiplier; // size: 4, offset: 148
    float weathering_height; // size: 4, offset: 144, unused
    float weathering_height_curve; // size: 4, offset: 184, unused
    float weathering_normal_mult; // size: 4, offset: 276
    float weathering_on_dirt_amount; // size: 4, offset: 268
    float weathering_thickness; // size: 4, offset: 200
    float weathering_variant; // size: 4, offset: 252, unused
    float weathering_tiling; // size: 4, offset: 280

    uint instance_seed;
};

layout(shared, binding = 1) uniform DebugBlock {
    uint debug;
};

uniform sampler2D noise_tiler_mask;
uniform sampler2D base_tiler_nan;
uniform sampler2D rock_detail_tiler_nar;
uniform sampler2D rock_detail_tiler_basecolor;
uniform sampler2D ceramic_detail_tiler_nar;
uniform sampler2D ceramic_detail_tiler_basecolor;
uniform sampler2D detail_trimsheet_nar;
uniform sampler2D detail_trimsheet_metallic_ceramic_masking;
uniform sampler2D metallic_lut;
uniform sampler2D weathering_albedo;
uniform sampler2D weathering_nar;

float randomValue(uint seed) {
    uint random = (seed << 13) ^ seed;
    random = (random * (random * random * 15731 + 789221) + 1376312589) & 0x7fffffff;
    return float(random) * uintBitsToFloat(0x30000000);
}

vec4 combine_triplanar_nar(vec4 nar_tiler, float mask, vec2 ao_rough_in) {
    vec2 normal = nar_tiler.yx * 2 - 1;
    vec2 temp_sq = normal * normal;
    float temp_z = reconstructNormalZ(normal);
    temp_z = -inversesqrt(max(max(temp_sq.x, temp_sq.y) / 16384.0, temp_z));
    normal *= temp_z * mask;
    vec2 ao_rough = nar_tiler.zw * mask + ao_rough_in;
    return vec4(normal, ao_rough);
}

void main() {
    vec4 random_floats = vec4(0.0, 0.0, randomValue(instance_seed), 0.0);
    random_floats.x = randomValue(instance_seed + 13);
    random_floats.y = randomValue(instance_seed + 57);
    random_floats.w = random_floats.y;

    random_floats = 100 * (random_floats - 0.5);
    vec2 rock_uvs = getTriplanarUVsCustomOffset(random_floats);
    vec2 ceramic_uvs = getTriplanarUVsCustomOffset(random_floats.zwxy);
    vec2 noise_tiler_uvs = getTriplanarUVs();
    random_floats += fragInstPosition.yzxz;

    vec3 sqrnormal = abs(dbg_fragTBN[2]) * abs(dbg_fragTBN[2]);
    vec4 normal_direction = vec4(clamp((sqrnormal / dot(sqrnormal, vec3(1.0))) * 1.2 - 0.1, 0.0, 1.0), 0.0);
    vec2 x0_0;
    vec2 x0_1;
    vec2 x0_2;
    vec2 ao_rough = vec2(0);
    if (normal_direction.x > 0.0) {
        vec4 noise_tiler = texture(noise_tiler_mask, -noise_mask_tiling * noise_tiler_uvs);
        noise_tiler = combine_triplanar_nar(noise_tiler, normal_direction.x, ao_rough);
        x0_0 = noise_tiler.xy;
        ao_rough = noise_tiler.zw;
    }
    if (normal_direction.y > 0.0) {
        vec4 noise_tiler = texture(noise_tiler_mask, -noise_mask_tiling * noise_tiler_uvs);
        noise_tiler = combine_triplanar_nar(noise_tiler, normal_direction.y, ao_rough);
        x0_1 = noise_tiler.xy;
        ao_rough = noise_tiler.zw;
    }
    if (normal_direction.z > 0.0) {
        vec4 noise_tiler = texture(noise_tiler_mask, -noise_mask_tiling * noise_tiler_uvs);
        noise_tiler = combine_triplanar_nar(noise_tiler, normal_direction.z, ao_rough);
        x0_2 = noise_tiler.xy;
        ao_rough = noise_tiler.zw;
    }

    vec3 alignment = vec3(x0_2.x + x0_1.y, x0_2.y + x0_0.y, x0_0.x + x0_1.x);
    vec3 debug_alignment = alignment;
    float normal_align = dot(dbg_fragTBN[2], alignment);
    alignment = (alignment - dbg_fragTBN[2] * normal_align) * 32;
    vec3 debug_noise_normal = alignment;

    float ceramic = max((max(fragInstPosition.z - (fd_world_offset.y * 1000.0 - 500.0), 0.0) / max(ceramic_height_blend_distance, 0.001)), 0.0);
    ceramic = pow(ceramic, ceramic_height_pow);
    ceramic = (flip_ceramic_height > 0.5) ? (1.0 - ceramic * ceramic_height_amount) : ceramic * ceramic_height_amount;

    float ceramic_amount = clamp(ceramic + ao_rough.y, 0.0, 1.0);
    sqrnormal = gamma(sqrnormal, 4.0) * abs(dbg_fragTBN[2]);
    normal_align = dot(sqrnormal, vec3(1.0));
    sqrnormal = clamp(sqrnormal / normal_align * 1.2 - 0.1, 0.0, 1.0);

    float noise_damage_mask = ceramic_amount - noise_damage_mask_color_amount;
    noise_damage_mask = clamp(noise_damage_mask * noise_damage_mask_color_sharpness, 0.0, 1.0) * noise_damage_mask_color_opacity;

    vec2 x1_0 = vec2(0);
    vec2 x1_1 = vec2(0);
    vec2 x1_2 = vec2(0);
    vec4 base_tiler_nar_sample;
    vec2 base_tiler_ao_rough = vec2(0);
    if (sqrnormal.x > 0.0) {
        vec4 base_tiler = texture(base_tiler_nan, -base_nar_tiling * noise_tiler_uvs);
        base_tiler = combine_triplanar_nar(base_tiler, sqrnormal.x, base_tiler_ao_rough);
        x1_0 = base_tiler.xy;
        base_tiler_ao_rough = base_tiler.zw;
    }

    if (sqrnormal.y > 0.0) {
        vec4 base_tiler = texture(base_tiler_nan, -base_nar_tiling * noise_tiler_uvs);
        base_tiler = combine_triplanar_nar(base_tiler, sqrnormal.y, base_tiler_ao_rough);
        x1_1 = base_tiler.xy;
        base_tiler_ao_rough = base_tiler.zw;
    }

    if (sqrnormal.z > 0.0) {
        vec4 base_tiler = texture(base_tiler_nan, -base_nar_tiling * noise_tiler_uvs);
        base_tiler = combine_triplanar_nar(base_tiler, sqrnormal.z, base_tiler_ao_rough);
        x1_2 = base_tiler.xy;
        base_tiler_ao_rough = base_tiler.zw;
    }

    float damage = clamp(base_tiler_ao_rough.x, 0.0, 1.0);
    damage = damage_base_ao_influence * (1.0 - pow(damage, damage_base_ao_curve));
    float damage_curved = damage;
    damage = clamp(ceramic_amount - damage * clamp(damage_amount * 2.0, 0.0, 1.0), 0.0, 1.0) - damage_amount;
    float damage_ceramic = damage;
    damage = clamp(damage * damage_sharpness, 0.0, 1.0);
    alignment = (1.0 - 2.0 * abs(damage - 0.5)) * alignment;

    vec3 base_normal = vec3(x1_2.x + x1_1.y, x1_2.y + x1_0.y, x1_0.x + x1_1.x);
    //base_normal = getTriplanarNormal(base_normal * 0.5 + 0.5);

    float base_normal_intensity = mix(rock_base_normal_intensity, ceramic_base_normal_intensity, damage);
    vec3 metallic_ceramic_mask = vec3(texture(detail_trimsheet_metallic_ceramic_masking, fragUV0).xy, 0.0);
    vec3 debug_metallic_ceramic_mask = metallic_ceramic_mask;
    metallic_ceramic_mask.yz = 1.0 - metallic_ceramic_mask.yx;
    float damage_mask = damage * metallic_ceramic_mask.y;

    vec4 rock_detail_nar = texture(rock_detail_tiler_nar, rock_uvs * rock_detail_tiling);
    vec3 rock_detail_basecolor = texture(rock_detail_tiler_basecolor, rock_uvs * rock_detail_tiling).xyz;
    vec4 ceramic_detail_nar = texture(ceramic_detail_tiler_nar, ceramic_uvs * ceramic_detail_tiling);
    vec3 ceramic_detail_basecolor = texture(ceramic_detail_tiler_basecolor, ceramic_uvs * ceramic_detail_tiling).xyz;

    vec3 detail_basecolor = mix(rock_detail_basecolor, ceramic_detail_basecolor, damage_mask);
    vec4 detail_nar = mix(rock_detail_nar, ceramic_detail_nar, damage_mask);

    vec3 detail_normal = vec3(detail_nar.xy * 2.0 - 1.0, 0.0);
    vec2 temp_sq_normal = detail_normal.xy * detail_normal.xy;
    detail_normal.z = reconstructNormalZ(detail_normal.xy);
    // detail_normal.z = -inversesqrt(max(detail_normal.z, max(temp_sq_normal.x, temp_sq_normal.y) / 16384));
    // detail_normal.xz = detail_normal.xy * detail_normal.z;
    // detail_normal.y = 0.0;

    float detail_ao = mix(rock_detail_ao_intensity, ceramic_detail_ao_intensity, damage_mask) * (detail_nar.z - 1.0) + 1.0;
    float base_ao = mix(rock_base_ao_intensity, ceramic_base_ao_intensity, damage_mask);

    vec2 base_ao_values = base_tiler_ao_rough.xx + vec2(-1.0, 0.25);
    base_ao = base_ao * base_ao_values.x + 1.0;

    float ao = detail_ao * base_ao;

    vec3 normal; // = getTriplanarNormal(detail_normal * 0.5 + 0.5);
    vec3 debug_detail_normal = normal;
    // normal_align = dot(dbg_fragTBN[2], normal);

    // normal = normal - normal_align * dbg_fragTBN[2];
    float normal_intensity = mix(rock_detail_normal_intensity, ceramic_detail_normal_intensity, damage_mask);
    normal = normal_intensity * detail_normal;

    //normal = base_normal * base_normal_intensity + normal;

    float base_color_factor = base_tiler_ao_rough.y - base_noise_color_amount;
    base_color_factor = clamp(base_color_factor * base_noise_color_sharpness, 0.0, 1.0) * base_noise_color_opacity;

    float debug_damage = damage;
    damage = 1.0 - damage * metallic_ceramic_mask.y;
    base_color_factor *= damage;

    vec3 base_color = sRGBFromIntensity(base_noise_color);

    vec3 debug_detail_basecolor = detail_basecolor;
    detail_basecolor = mix(detail_basecolor, base_color, base_color_factor);
    vec3 debug_after_mix_detail_basecolor = detail_basecolor;
    float noise_color_mask = ao_rough.x - noise_mask_color_amount;
    noise_color_mask = clamp(noise_color_mask * noise_mask_color_sharpness, 0.0, 1.0);
    noise_color_mask = noise_color_mask * mix(noise_mask_color_opacity, noise_mask_color_ceramic_opacity, damage_mask);

    vec3 srgb_noise_mask_color = sRGBFromIntensity(noise_mask_color);
    vec3 before_noisemask_color = detail_basecolor;
    detail_basecolor = mix(detail_basecolor, srgb_noise_mask_color, noise_color_mask);
    vec3 after_noisemask_color = detail_basecolor;

    vec3 srgb_noise_damage_mask_color = sRGBFromIntensity(noise_damage_mask_color);
    damage = damage * noise_damage_mask;
    base_color = mix(detail_basecolor, srgb_noise_damage_mask_color, damage);

    alignment = alignment * damage_edge_normal_intensity + normal;

    vec4 detail_trimsheet_nar_sample = texture(detail_trimsheet_nar, fragUV0);
    vec2 metallic_lut_uvs = vec2(detail_trimsheet_nar_sample.w, 0.5);
    vec3 metallic_lut_sample = texture(metallic_lut, metallic_lut_uvs).xyz;

    base_color = mix(base_color, metallic_lut_sample, metallic_ceramic_mask.x);
    float roughness = mix(detail_trimsheet_nar_sample.w, detail_nar.w, metallic_ceramic_mask.x);
    ao = detail_trimsheet_nar_sample.z * ((1.0 - detail_ao * base_ao) * metallic_ceramic_mask.x + ao);
    vec3 trimsheet_normal = vec3(detail_trimsheet_nar_sample.xy * 2.0 - 1.0, 0.0);
    trimsheet_normal.z = reconstructNormalZ(trimsheet_normal.xy);
    //trimsheet_normal = getTriplanarNormal(vec3(detail_trimsheet_nar_sample.x, 0.0, detail_trimsheet_nar_sample.y));
    normal = reorientNormalMaps(normal, trimsheet_normal);
    //normal = vec3(normal.x, -normal.z, normal.y);
    float metallic = metallic_ceramic_mask.x;

    base_color = clamp(base_color, 0.0, 1.0);

    switch (debug) {
    case 1:
        fragColor = vec4(base_color.xyz, 1.0);
        break;
    case 2:
        fragColor = vec4(vec3(roughness), 1.0);
        break;
    case 3:
        fragColor = vec4(vec3(ao), 1.0);
        break;
    case 4:
        fragColor = vec4(vec3(metallic), 1.0);
        break;
    case 5:
        fragColor = vec4(abs(normal), 1.0);
        break;
    case 6:
        fragColor = vec4(abs(base_normal), 1.0);
        break;
    case 7:
        fragColor = vec4(detail_nar.xyz, 1.0);
        break;
    case 8:
        fragColor = vec4(vec3(debug_damage), 1.0);
        break;
    case 9:
        fragColor = vec4(vec3(debug_alignment), 1.0);
        break;
    case 10:
        fragColor = vec4(vec3(debug_noise_normal), 1.0);
        break;
    case 11:
        fragColor = vec4(vec3(debug_detail_normal), 1.0);
        break;
    case 12:
        fragColor = vec4(vec3(debug_metallic_ceramic_mask), 1.0);
        break;
    case 13:
        fragColor = vec4(vec3(damage_curved), 1.0);
        break;
    case 14:
        fragColor = vec4(vec3(damage_ceramic), 1.0);
        break;
    case 15:
        fragColor = vec4(vec3(ceramic), 1.0);
        break;
    case 16:
        fragColor = vec4(vec3(trimsheet_normal), 1.0);
        break;
    case 17:
        fragColor = vec4(vec3(debug_detail_basecolor), 1.0);
        break;
    case 18:
        fragColor = vec4(vec3(debug_after_mix_detail_basecolor), 1.0);
        break;
    case 19:
        fragColor = vec4(vec3(before_noisemask_color), 1.0);
        break;
    case 20:
        fragColor = vec4(vec3(after_noisemask_color), 1.0);
        break;
    default:
        fragColor = calculateLighting(vec4(base_color.xyz, 1.0), roughness, metallic, 0.0, 1.0, normal, 1.25, 1.1);
        //fragColor += vec4(emissive_color * emissive_amount, 1.0);
    }

}
