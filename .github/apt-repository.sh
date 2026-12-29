#!/bin/sh
# Writes and signs the indexes of an apt repository, from the packages in its
# pool, with the only key that gpg has:
#   apt-repository.sh FOLDER
set -eu
cd "$1"
suite=dists/stable

for arch in amd64 arm64; do
	index=$suite/main/binary-$arch
	mkdir -p "$index/by-hash/SHA256"
	apt-ftparchive --arch "$arch" packages pool > "$index/Packages"
	[ -s "$index/Packages" ] || { echo "the pool has no package for $arch" >&2; exit 1; }
	gzip -9nkf "$index/Packages"
	# GitHub Pages keeps each file for some minutes, so a computer may get the
	# Release of one version and the Packages of another. By its hash it gets the
	# one it asks for; the earlier ones stay. It asks by the strongest hash of the
	# Release, so that one names no other than SHA256.
	for file in "$index/Packages" "$index/Packages.gz"; do
		hash=$(sha256sum "$file")
		cp "$file" "$index/by-hash/SHA256/${hash%% *}"
	done
done

rm -f "$suite/Release" "$suite/Release.gpg" "$suite/InRelease"
release=$(mktemp)
trap 'rm -f "$release"' EXIT
apt-ftparchive \
	-o APT::FTPArchive::Release::Origin=Ahoy \
	-o APT::FTPArchive::Release::Label=Ahoy \
	-o APT::FTPArchive::Release::Suite=stable \
	-o APT::FTPArchive::Release::Codename=stable \
	-o APT::FTPArchive::Release::Architectures="amd64 arm64" \
	-o APT::FTPArchive::Release::Components=main \
	-o APT::FTPArchive::Release::Acquire-By-Hash=yes \
	-o APT::FTPArchive::Release::MD5=false \
	-o APT::FTPArchive::Release::SHA1=false \
	-o APT::FTPArchive::Release::SHA512=false \
	release "$suite" > "$release"
cat "$release" > "$suite/Release"
gpg --batch --digest-algo SHA512 --clearsign -o "$suite/InRelease" "$suite/Release"
gpg --batch --digest-algo SHA512 --armor --detach-sign -o "$suite/Release.gpg" "$suite/Release"
