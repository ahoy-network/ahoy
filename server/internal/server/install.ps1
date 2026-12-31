# Installs the ahoy program for this user on Windows, signs in and connects the
# agents of this computer. It needs no administrator and does not change the PATH.
# Its options are those of `ahoy setup`:
#   & ([scriptblock]::Create((irm <address>/install.ps1))) --yes
#
#   AHOY_INSTALL_DIR   where to put it (~\.local\bin)
#   AHOY_RELEASES      where to download it from

# Everything is in a block, so half a download runs nothing and nothing of it
# stays in the session of whoever pastes it. It never says exit, which would
# close their window.
& {
	$ErrorActionPreference = 'Stop'
	$ProgressPreference = 'SilentlyContinue' # drawing it makes the download slow
	$server = @SERVER@
	$releases = if ($env:AHOY_RELEASES) { $env:AHOY_RELEASES } else { 'https://github.com/ahoy-network/ahoy/releases' }
	$dir = if ($env:AHOY_INSTALL_DIR) { $env:AHOY_INSTALL_DIR } else { Join-Path $HOME '.local\bin' }
	if ($releases -notmatch '^(https://|http://localhost:|http://127\.0\.0\.1:)') {
		throw 'ahoy: AHOY_RELEASES has to be an https address'
	}
	if ($env:OS -ne 'Windows_NT') {
		throw "ahoy: this is for Windows; on macOS and Linux run: curl -fsSL $server/install.sh | sh"
	}
	# A 32-bit PowerShell says the processor of the system in the second one.
	$processor = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
	$arch = switch ($processor) {
		'AMD64' { 'amd64' }
		'ARM64' { 'arm64' }
		default { throw "ahoy: there is no ahoy for a $processor processor" }
	}
	[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

	$tmp = Join-Path ([IO.Path]::GetTempPath()) ('ahoy-' + [guid]::NewGuid())
	$null = New-Item -ItemType Directory -Path $tmp
	try {
		$pack = "ahoy_windows_$arch.tar.gz"
		Write-Host 'Downloading ahoy...'
		Invoke-WebRequest -UseBasicParsing "$releases/latest/download/checksums.txt" -OutFile "$tmp\checksums.txt"
		$want = Get-Content "$tmp\checksums.txt" | ForEach-Object {
			$sum, $name = $_ -split '\s+', 2
			if ($name -eq $pack) { $sum }
		}
		if (-not $want) { throw 'ahoy: the latest version is not published for Windows' }
		Invoke-WebRequest -UseBasicParsing "$releases/latest/download/$pack" -OutFile "$tmp\$pack"
		$sha = [Security.Cryptography.SHA256]::Create()
		$got = [BitConverter]::ToString($sha.ComputeHash([IO.File]::ReadAllBytes("$tmp\$pack"))) -replace '-', ''
		if ($got -ne $want) { throw 'ahoy: the download is damaged; nothing was installed' }
		# The one of Windows: that of Git takes C: for another computer.
		& "$env:SystemRoot\System32\tar.exe" -xzf "$tmp\$pack" -C $tmp ahoy.exe
		if ($LASTEXITCODE) { throw 'ahoy: the download cannot be opened; nothing was installed' }

		# An open chat may be running the one before. Windows does not replace it,
		# but lets it change its name.
		$null = New-Item -ItemType Directory -Force -Path $dir
		$exe = Join-Path (Resolve-Path -LiteralPath $dir).ProviderPath 'ahoy.exe'
		$new = "$exe.new-$([guid]::NewGuid())"
		$old = "$exe.old-$([guid]::NewGuid())"
		# An antivirus may have it open for a moment.
		function Move-Patiently($from, $to) {
			for ($i = 1; ; $i++) {
				try { return [IO.File]::Move($from, $to) } catch { if ($i -eq 10) { throw } }
				Start-Sleep -Milliseconds 200
			}
		}
		Copy-Item -LiteralPath "$tmp\ahoy.exe" -Destination $new
		if (Test-Path -LiteralPath $exe) { Move-Patiently $exe $old }
		try {
			Move-Patiently $new $exe
		} catch {
			if (Test-Path -LiteralPath $old) { Move-Patiently $old $exe }
			throw
		}
		Get-ChildItem -LiteralPath (Split-Path $exe) -Filter 'ahoy.exe.old-*' | Remove-Item -Force -ErrorAction SilentlyContinue
	} finally {
		Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
	}
	Write-Host "Installed ahoy $(& $exe version) in $(Split-Path $exe)"

	$ahoy = 'ahoy'
	$found = Get-Command ahoy -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
	if (-not $found -or $found.Source -ne $exe) {
		$ahoy = "& '$($exe -replace "'", "''")'"
		Write-Host "Your agents will find it there. To run it by its name, put $(Split-Path $exe) in your PATH."
	}
	Write-Host ''

	& $exe setup --server $server @args
	if ($LASTEXITCODE) {
		throw "ahoy is installed. To go on later, run: $ahoy setup --server $server"
	}
} @args
