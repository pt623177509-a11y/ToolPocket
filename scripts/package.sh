#!/bin/sh
# 打包一个或全部应用，产物统一输出到 build/。
#
# 用法：
#   scripts/package.sh [suite|ignite|vivaapi|pdma|history|elk|all] [viva package 的其他参数]
#
# 示例：
#   scripts/package.sh all
#   scripts/package.sh ignite --no-sign
set -eu
cd "$(dirname "$0")/.."

target="${1:-all}"
if [ $# -gt 0 ]; then
	shift
fi

package() {
	app="$1"
	shift
	go tool viva package -C "cmd/$app" "$@"
}

case "$target" in
suite)
	package toolpocket "$@"
	;;
ignite)
	package ignite "$@"
	;;
vivaapi)
	package vivaapi "$@"
	;;
pdma)
	package pdma "$@"
	;;
history)
	package history "$@"
	;;
elk)
	package elk "$@"
	;;
all)
	for app in toolpocket ignite vivaapi pdma history elk; do
		package "$app" "$@"
	done
	;;
*)
	echo "用法: $0 [suite|ignite|vivaapi|pdma|history|elk|all] [viva package 参数]" >&2
	exit 2
	;;
esac
