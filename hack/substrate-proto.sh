#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Regenerates Go protobuf and gRPC stubs from vendored Agent Substrate v1.1.0 protos.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

gen() {
  local proto="$1" out_dir="$2" go_pkg="$3"
  mkdir -p "$out_dir"
  protoc \
    -I third_party/substrate/proto \
    --go_out="$out_dir" --go_opt=paths=source_relative \
    --go_opt="M${proto}=${go_pkg}" \
    --go-grpc_out="$out_dir" --go-grpc_opt=paths=source_relative \
    --go-grpc_opt="M${proto}=${go_pkg}" \
    "third_party/substrate/proto/${proto}"

  # Flatten nested subdir produced by paths=source_relative into out_dir.
  local sub_dir
  sub_dir="${out_dir}/$(dirname "$proto")"
  if [[ -d "$sub_dir" && "$sub_dir" != "$out_dir" ]]; then
    mv "${sub_dir}"/*.pb.go "$out_dir/"
    rm -rf "${out_dir}/$(echo "$proto" | cut -d/ -f1)"
  fi

  # Ensure SPDX header on generated files so task spdx passes.
  for f in "$out_dir"/*.pb.go; do
    if [[ "$(head -n 1 "$f")" != "// SPDX-License-Identifier: Apache-2.0" ]]; then
      printf '// SPDX-License-Identifier: Apache-2.0\n\n' | cat - "$f" > "${f}.tmp"
      mv "${f}.tmp" "$f"
    fi
  done
}

gen "credprovider/v1/credprovider.proto" \
  "internal/substrateproto/credproviderv1" \
  "github.com/Smana/maku/internal/substrateproto/credproviderv1;credproviderv1"

gen "ateapi/v1/ateapi.proto" \
  "internal/substrateproto/ateapiv1" \
  "github.com/Smana/maku/internal/substrateproto/ateapiv1;ateapiv1"
