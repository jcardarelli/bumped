"""Platform transition for multi-arch OCI images.

Adapted from the rules_oci multi_architecture_image example
(https://github.com/bazel-contrib/rules_oci/tree/main/examples/multi_architecture_image):
builds the same oci_image once per requested platform so an
oci_image_index can aggregate the per-arch results.
"""

def _multiarch_transition(settings, attr):
    return [
        {"//command_line_option:platforms": str(platform)}
        for platform in attr.platforms
    ]

multiarch_transition = transition(
    implementation = _multiarch_transition,
    inputs = [],
    outputs = ["//command_line_option:platforms"],
)

def _impl(ctx):
    return DefaultInfo(files = depset(ctx.files.image))

multi_arch = rule(
    implementation = _impl,
    attrs = {
        "image": attr.label(cfg = multiarch_transition),
        "platforms": attr.label_list(),
        "_allowlist_function_transition": attr.label(
            default = "@bazel_tools//tools/allowlists/function_transition_allowlist",
        ),
    },
)
