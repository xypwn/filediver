#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec2 fragUV1;

layout(shared, binding = 0) uniform SquidRuinSettingsBlock {
    int instance_seed;
    float surface_tiling;
    float emissive_power;
    vec3 emissive_color;
};

layout(shared, binding = 1) uniform DebugBlock {
    uint debug;
};

uniform sampler2D emissive;
uniform sampler2D mask;
uniform sampler2D normal_map;
uniform sampler2DArray albedo_array;
uniform sampler2DArray normal_array;

void main() {
    int random = (instance_seed << 13) ^ instance_seed;
    int random2 = random * random * 15731 + 789221;
    random = (random * random2 + 1376312589) & 0x7fffffff;
    vec4 random_floats = vec4(float(random), float(random) * uintBitsToFloat(0x30000000), 0.0, 0.0);
    random_floats.z = dot(random_floats.yy, random_floats.yy);
    random_floats.w = inversesqrt(random_floats.z);

    vec4 texalign;
    texalign.y = random_floats.y * random_floats.w;
    texalign.x = -texalign.y;
    texalign.z = dot(fragUV0, texalign.xy);
    texalign.w = dot(fragUV0, texalign.yy);

    vec2 surface_uvs = fragUV0;
    if (random_floats.z > 1e-06) {
        surface_uvs = texalign.zw;
    }
    surface_uvs = surface_tiling * (random_floats.x * vec2(uintBitsToFloat(805306368), uintBitsToFloat(805306368)) + surface_uvs);

    vec4 mask_sample = texture(mask, fragUV0);
    vec3 uv0 = vec3(surface_uvs, 0.0);
    vec3 uv1 = vec3(surface_uvs, 1.0);
    vec3 uv2 = vec3(surface_uvs, 2.0);
    vec3 uv3 = vec3(surface_uvs, 3.0);
    vec3 uv4 = vec3(surface_uvs, 4.0);

    vec3 albedo_layer0 = texture(albedo_array, uv0).xyz;
    vec4 albedo_layer1 = texture(albedo_array, uv1);
    vec4 albedo_layer2 = texture(albedo_array, uv2);
    vec4 albedo_layer3 = texture(albedo_array, uv3);
    vec4 albedo_layer4 = texture(albedo_array, uv4);

    vec4 normal_layer0 = texture(normal_array, uv0);
    vec4 normal_layer1 = texture(normal_array, uv1);
    vec4 normal_layer2 = texture(normal_array, uv2);
    vec4 normal_layer3 = texture(normal_array, uv3);
    vec4 normal_layer4 = texture(normal_array, uv4);

    mask_sample.w = clamp(mask_sample.w / albedo_layer4.w, 0.0, 1.0);
    mask_sample.z = clamp(mask_sample.z / albedo_layer3.w, 0.0, 1.0);
    mask_sample.y = clamp(mask_sample.y / albedo_layer2.w, 0.0, 1.0);
    mask_sample.x = clamp(mask_sample.x / albedo_layer1.w, 0.0, 1.0);

    // a * (y - x) + x
    vec3 base_color = mix(albedo_layer0, albedo_layer1.xyz, mask_sample.x);
    base_color = gamma(abs(base_color), 1.0 / 2.2);
    albedo_layer2.xyz = gamma(abs(albedo_layer2.xyz), 1.0 / 2.2);

    bvec3 bright_bool = lessThan(vec3(0.5), base_color);
    vec3 bright = vec3(bright_bool.x ? 1.0 : 0.0, bright_bool.y ? 1.0 : 0.0, bright_bool.z ? 1.0 : 0.0);
    vec3 dim_color = vec3(bright_bool.x ? 0.0 : 1.0, bright_bool.y ? 0.0 : 1.0, bright_bool.z ? 0.0 : 1.0);

    vec3 temp = 1.0 - 2.0 * (base_color - 0.5);
    temp = 1.0 - (1.0 - albedo_layer2.xyz) * temp;

    base_color = mask_sample.y * ((bright * temp + (2 * (dim_color * (base_color * albedo_layer2.xyz)))) - base_color) + base_color;

    base_color = gamma(abs(base_color), 2.2);
    base_color = mix(base_color, albedo_layer3.xyz, mask_sample.z);
    base_color = clamp(mix(base_color, albedo_layer4.xyz, mask_sample.w), 0.0, 1.0);

    vec4 combined_normal = mix(normal_layer0, normal_layer1, mask_sample.x);
    combined_normal.xyz = mix(combined_normal.xyz, normal_layer2.xyz, mask_sample.y);

    float rough = (combined_normal.w > 0.5) ? 1.0 : 0.0;
    float smooth_float = (combined_normal.w <= 0.5) ? 1.0 : 0.0;
    float normal_roughness = 1.0 - (1.0 - 2.0 * (combined_normal.w - 0.5)) * (1.0 - normal_layer2.w);

    rough = rough * normal_roughness + dot(vec2(normal_layer2.w * combined_normal.w), vec2(smooth_float));
    combined_normal.w = mix(rough, combined_normal.w, mask_sample.y);

    combined_normal = mix(combined_normal, normal_layer3, mask_sample.z);
    combined_normal = mix(combined_normal, normal_layer4, mask_sample.w);

    vec3 normal_sample = texture(normal_map, fragUV0).xyz;
    vec3 normal = 2 * normal_sample - 1.0;
    normal.z = reconstructNormalZ(normal.xy);

    vec3 detail_normal;
    detail_normal.xy = 2.0 * combined_normal.xy - 1.0;
    detail_normal.z = reconstructNormalZ(detail_normal.xy);
    detail_normal = normalize(detail_normal);

    normal = reorientNormalMaps(normal, detail_normal);
    float roughness = clamp(combined_normal.w, 0.0, 1.0) * 0.955 + 0.045;
    float metallic = mask_sample.w;

    float emissive_amount = texture(emissive, fragUV0).x * emissive_power;

    switch (debug) {
    case 1:
        fragColor = vec4(base_color.xyz, 1.0);
        break;
    default:
        fragColor = calculateLighting(vec4(sqrt(base_color.xyz), 1.0), roughness, metallic, 0.0, 1.0, normal, 1.0, 1.0);
        fragColor += vec4(emissive_color * emissive_amount, 1.0);
    }

}
