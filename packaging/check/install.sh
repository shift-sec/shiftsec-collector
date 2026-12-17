#!/bin/bash
set -euo pipefail

version=$1
arch=$2
image=$3
sha=$4
package="shiftsec-collector_${version}_${arch}.deb"
export DEBIAN_FRONTEND=noninteractive

test "$(dpkg --print-architecture)" = "$arch"
digest=$(/check checksum "$package")
apt install -y "./$package"
installed=$(dpkg-query -W -f='${Status} ${Version} ${Architecture}' shiftsec-collector)
test "$installed" = "install ok installed $version $arch"

/check "$version" "$arch" "${image%:*}" "${image#*:}"
apt remove -y shiftsec-collector
test ! -e /usr/bin/shiftsec-collector
if dpkg-query -W -f='${Status}' shiftsec-collector 2>/dev/null | grep -qx 'install ok installed'; then
    exit 1
fi

echo "Acceptance image=$image sha=$sha package=$package sha256=$digest dpkg='$installed' heartbeat=ok inventory=ok removal=ok"
