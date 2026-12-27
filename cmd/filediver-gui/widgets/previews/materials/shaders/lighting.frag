// note - this file is meant to be included in other shader source, not to be used standalone
// hence the missing #version directive

in vec3 fragTangentLightPosition; // tangent meaning in tangent space
in vec3 fragTangentViewPosition;
in vec3 fragTangentFragmentPosition;

uniform sampler2D ibl_brdf_lut;

layout(shared, binding = 10) uniform LightingBlock {
    vec3 ambient_color;
    vec3 light_color;
    uint disable_tone_mapping;
};

// Normal is expected to be in tangent space
vec4 calculateLighting(vec4 base_color, float roughness, float metallic, float specular, float ambient_occlusion, vec3 normal, vec3 emissive_color, float emissive_intensity, float saturation, float contrast) {
    if(gl_FrontFacing) {
        normal = -normal;
    }
    vec3 ambient = ambient_color * ambient_occlusion;
    vec3 lightDirection = normalize(fragTangentLightPosition - fragTangentFragmentPosition);
    vec3 diffuse = max(dot(normal, lightDirection), 0) * light_color;

    vec3 specularColor = mix(vec3(max(specular, 0.04)), base_color.rgb, metallic);

    vec3 viewDirection = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    vec3 reflectDirection = reflect(-lightDirection, normal);
    vec3 halfwayDirection = normalize(lightDirection + viewDirection);

    // blinn specular reflectance
    float NdH = max(dot(normal, halfwayDirection), 0.001);
    float HdV = max(dot(halfwayDirection, viewDirection), 0.001);
    float NdL = max(dot(normal, lightDirection), 0.0);
    float NdV = max(dot(normal, viewDirection), 0.001);

    vec3 specularFresnel = mix(specularColor, ambient, pow(1.01 - HdV, 5.0));
    float k = 1.999 / (roughness * roughness);

    vec3 blinnSpecularRef = min(1.0, 3.0 * 0.0398 * k) * pow(NdH, min(10000.0, k)) * specularFresnel * vec3(NdL);
    vec3 diffRef = (vec3(1.0) - specularFresnel) * (1.0 / 3.1415926) * NdL;

    vec3 reflectedLight = blinnSpecularRef * light_color;
    vec3 diffuseLight = diffRef * light_color;

    // ibl lighting
    vec2 brdf = texture(ibl_brdf_lut, vec2(max(NdV, 0.0), roughness)).xy;
    vec3 iblspec = min(vec3(0.99), mix(specularColor, vec3(1.0), pow(1.01 - NdV, 5.0))) * brdf.x + brdf.y;
    reflectedLight += iblspec * ambient;
    diffuseLight += ambient * (1.0 / 3.1415926);

    //vec3 specular = pow(NdH, 32.0) * light_color;
    // adjust saturation
    base_color.rgb = rgb2hsv(base_color.rgb);
    base_color.g *= saturation;
    base_color.rgb = hsv2rgb(base_color.rgb);
    // adjust contrast
    base_color.rgb = (base_color.rgb - 0.5) * contrast + 0.5;

    vec4 result = vec4(diffuseLight * mix(base_color.rgb, vec3(0.0), metallic) + reflectedLight, 1.0);
    result.rgb += emissive_color * emissive_intensity;

    if (disable_tone_mapping == 1) {
        return result;
    }

    // Tone Mapping - Khronos PBR Neutral
    // https://github.com/KhronosGroup/ToneMapping/blob/main/PBR_Neutral/README.md#pbr-neutral-specification
    const float F90 = 0.04; // Fresnel reflection for IoR 1.5 materials at 90 degrees angle of incidence
    const float Ks = 0.8 - F90; // parameter controlling when highlight compression starts.
    const float Kd = 0.15; // parameter controlling speed of desaturation.
    float x = min(min(result.r, result.g), result.b);
    float f = x <= (2 * F90) ? x - pow(x, 2.0) / (4 * F90) : F90;
    float p = max(max(result.r - f, result.g - f), result.b - f);
    float pn = 1.0 - pow(1.0 - Ks, 2.0) / (p + 1.0 - 2.0 * Ks);
    float g = 1.0 / (Kd * (p - pn) + 1.0);

    result.rgb = (p <= Ks) ? result.rgb - f : (result.rgb - f) * (pn / p) * g + vec3(pn) * (1.0 - g);

    return result;
}
