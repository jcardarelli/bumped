"use strict";
// Entry point for the Bazel-hosted Spectral lint (see D10 in
// docs/ci-bazel-performance.md). The CLI's dist/index.js is CommonJS and
// starts yargs (demandCommand + .argv) at import time, so requiring it
// runs the lint with this process's arguments, which the js_binary /
// js_test targets in BUILD.bazel supply.
require("@stoplight/spectral-cli/dist/index.js");
