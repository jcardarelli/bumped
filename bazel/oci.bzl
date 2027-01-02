"""Multi-arch OCI image macro (see D11 in docs/ci-bazel-performance.md).

Wraps the per-package wiring rules_oci needs for a Go binary image:
a tar.bzl layer, an oci_image, per-platform builds through a transition
that also pins the shipped binary configuration (race=false, pure),
aggregation into an oci_image_index, and load targets for both the
multi-arch OCI-layout tarball and a single-arch docker-format tarball
(the latter because `docker load` of an OCI index tarball does not
reliably register the tag on Docker daemons without the containerd
snapshotter, which the CI smoke test depends on).

Adapted from the rules_oci multi_architecture_image example
(https://github.com/bazel-contrib/rules_oci/tree/main/examples/multi_architecture_image).
"""

load("@rules_oci//oci:defs.bzl", "oci_image", "oci_image_index", "oci_load")
load("@tar.bzl", "mutate", "tar")

def _multiarch_transition(settings, attr):
    return [
        {
            "//command_line_option:platforms": str(platform),
            # The shipped binary configuration, enforced here rather than
            # by caller flags: never race-instrumented (the generated CI
            # rc and .bazelrc both enable race, which would otherwise
            # leak into the image, and race+pure fails analysis outright
            # for the cross-compiled arm64 leg under `bazel test`).
            "@rules_go//go/config:pure": True,
            "@rules_go//go/config:race": False,
        }
        for platform in attr.platforms
    ]

_multiarch = transition(
    implementation = _multiarch_transition,
    inputs = [],
    outputs = [
        "//command_line_option:platforms",
        "@rules_go//go/config:pure",
        "@rules_go//go/config:race",
    ],
)

def _multi_arch_impl(ctx):
    return DefaultInfo(files = depset(ctx.files.image))

_multi_arch = rule(
    implementation = _multi_arch_impl,
    attrs = {
        "image": attr.label(cfg = _multiarch),
        "platforms": attr.label_list(),
        "_allowlist_function_transition": attr.label(
            default = "@bazel_tools//tools/allowlists/function_transition_allowlist",
        ),
    },
)

def multi_arch_oci_image(binary, base, entrypoint, repo_tags):
    """Create a multi-arch OCI image for a binary in the caller's package.

    Creates app_layer (tar), image (oci_image), linux_amd64/linux_arm64
    platforms, images (per-platform transition), index
    (oci_image_index), image_load (oci_load, format=oci, for the index),
    image_load_amd64 (oci_load, docker format, via image_amd64, a
    single-platform instance of the same transition, for `docker load`
    smoke tests), and the image_tarball /
    image_tarball_amd64 filegroups exporting their tarballs. All are
    manual-tagged so `bazel test //...` does not build them; build the
    tarballs by explicit label.

    Args:
        binary: label of the go_binary to layer into the image.
        base: base image label (an oci.pull repo, resolved per platform).
        entrypoint: container entrypoint argv.
        repo_tags: tags for the loaded image, e.g. ["bumped:latest"].
    """
    tar(
        name = "app_layer",
        srcs = [binary],
        include_runfiles = False,
        mutate = mutate(strip_prefix = native.package_name()),
    )

    oci_image(
        name = "image",
        base = base,
        entrypoint = entrypoint,
        tags = ["manual"],
        tars = [":app_layer"],
    )

    native.platform(
        name = "linux_amd64",
        constraint_values = [
            "@platforms//cpu:x86_64",
            "@platforms//os:linux",
        ],
    )

    native.platform(
        name = "linux_arm64",
        constraint_values = [
            "@platforms//cpu:arm64",
            "@platforms//os:linux",
        ],
    )

    _multi_arch(
        name = "images",
        image = ":image",
        platforms = [
            ":linux_amd64",
            ":linux_arm64",
        ],
        tags = ["manual"],
    )

    # Single-platform instance of the same transition for the
    # docker-format tarball below: routing :image through it pins
    # race=false + pure (and linux/amd64) regardless of the caller's
    # command-line config, instead of inheriting host-config race/pure
    # flags. The amd64 configured target is identical to the amd64
    # branch of :images, so building both tarballs shares one compile.
    _multi_arch(
        name = "image_amd64",
        image = ":image",
        platforms = [":linux_amd64"],
        tags = ["manual"],
    )

    oci_image_index(
        name = "index",
        images = [":images"],
        tags = ["manual"],
    )

    oci_load(
        name = "image_load",
        format = "oci",
        image = ":index",
        repo_tags = repo_tags,
        tags = ["manual"],
    )

    oci_load(
        name = "image_load_amd64",
        image = ":image_amd64",
        repo_tags = repo_tags,
        tags = ["manual"],
    )

    native.filegroup(
        name = "image_tarball",
        srcs = [":image_load"],
        output_group = "tarball",
        tags = ["manual"],
    )

    native.filegroup(
        name = "image_tarball_amd64",
        srcs = [":image_load_amd64"],
        output_group = "tarball",
        tags = ["manual"],
    )
