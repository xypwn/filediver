#version 430 core

layout(location = 0) in vec3 inPosition;
layout(location = 7) in mat4 instModel;
layout(location = 14) in uvec4 indices;
layout(location = 15) in vec4 weights;

#define MAX_BONES 256
layout(shared, binding = 11) uniform BoneMatricesBlock {
    uint animate;
    int debugBone;
    mat4 bones[MAX_BONES];
};

uniform mat4 model;
uniform mat4 view;
uniform mat4 projection;

void main() {
    vec4 position = vec4(inPosition, 1.0);
    if (animate != 0) {
        position = bones[indices.x] * vec4(inPosition, 1.0) * weights.x
            + bones[indices.y] * vec4(inPosition, 1.0) * weights.y
            + bones[indices.z] * vec4(inPosition, 1.0) * weights.z
            + bones[indices.w] * vec4(inPosition, 1.0) * weights.w;
    }
    gl_Position = projection * view * model * instModel * position;
}