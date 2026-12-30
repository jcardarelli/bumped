# Exposes the pinned node distribution (bin/node, bin/npm, lib/...) so bazel
# targets can reference e.g. @nodejs_linux_amd64//:bin/node directly.
exports_files(
    glob(["**"]),
    visibility = ["//visibility:public"],
)