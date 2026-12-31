# cgr test kit for Windows: compiles every example with cgrc.exe and compares its output with the .out file next
# to it, then runs wintest (the parts of the runtime that are different on Windows) and cgrc test.
#
#   run-tests.cmd                 (or: powershell -ExecutionPolicy Bypass -File run-tests.ps1)
#   run-tests.cmd -Only dates     (only the examples whose name contains "dates")
#
# Needs gcc of MinGW-w64 in PATH (see README-windows.md). The results are also written to results.txt.
param([string]$Only = "")

$ErrorActionPreference = "Continue"
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8   # cgr programs write UTF-8
$kit = Split-Path -Parent $MyInvocation.MyCommand.Path
$cgrc = Join-Path $kit "cgrc.exe"
$work = Join-Path ([System.IO.Path]::GetTempPath()) "cgr-testkit"
$log = Join-Path $kit "results.txt"
$script:passed = 0
$script:failed = 0
$script:failures = @()
$script:skipped = 0
$script:skips = @()
$script:hinted = @{}

function Say([string]$s) {
    Write-Host $s
    Add-Content -Path $log -Value $s -Encoding UTF8
}

function Result([string]$name, [bool]$good, [string]$detail) {
    if ($good) {
        $script:passed++
        Say ("  ok   " + $name)
    } else {
        $script:failed++
        $script:failures += $name
        Say ("  FAIL " + $name)
        if ($detail) { Say ($detail -replace "(?m)^", "         ") }
    }
}

# NeedsLibrary gives the library (zlib, OpenSSL) a failed build lacked, "" when the build failed for another reason.
function NeedsLibrary([string]$msgs) {
    $m = [regex]::Match($msgs, "cgrc: the program uses (\w+), which the C compiler")
    if ($m.Success) { return $m.Groups[1].Value }
    if ($msgs -match "zlib\.h:") { return "zlib" }
    if ($msgs -match "openssl/ssl\.h:") { return "OpenSSL" }
    return ""
}

# Skipped reports a program that cannot be built because gcc lacks a library, with the advice of cgrc once per library.
function Skipped([string]$name, [string]$lib, [string]$msgs) {
    $script:skipped++
    $script:skips += $name
    Say ("  skip " + $name + " (needs " + $lib + ", which the C compiler cannot find)")
    if (-not $script:hinted.ContainsKey($lib)) {
        $script:hinted[$lib] = $true
        $m = [regex]::Match($msgs, "(?m)^cgrc: the program uses .*$")
        if ($m.Success) { Say ("         " + $m.Value.Trim()) } else { Say "         (cgrc app doctor says how to install it)" }
    }
}

# Runs exe in dir with an empty input; gives @(exit code, stdout bytes, stderr text). Stops it after $seconds.
function RunProgram([string]$exe, [string]$dir, [int]$seconds, [string]$arguments = "") {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $exe
    $psi.Arguments = $arguments
    $psi.WorkingDirectory = $dir
    $psi.UseShellExecute = $false
    $psi.RedirectStandardInput = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $p = [System.Diagnostics.Process]::Start($psi)
    $p.StandardInput.Close()
    $outMs = New-Object System.IO.MemoryStream
    $errMs = New-Object System.IO.MemoryStream
    $t1 = $p.StandardOutput.BaseStream.CopyToAsync($outMs)
    $t2 = $p.StandardError.BaseStream.CopyToAsync($errMs)
    if (-not $p.WaitForExit($seconds * 1000)) {
        $p.Kill()
        $p.WaitForExit()
        return @(-1, [byte[]]@(), "stopped after $seconds seconds")
    }
    $t1.Wait()
    $t2.Wait()
    return @($p.ExitCode, $outMs.ToArray(), [System.Text.Encoding]::UTF8.GetString($errMs.ToArray()))
}

function SameBytes([byte[]]$a, [byte[]]$b) {
    if ($a.Length -ne $b.Length) { return $false }
    for ($i = 0; $i -lt $a.Length; $i++) { if ($a[$i] -ne $b[$i]) { return $false } }
    return $true
}

# The first lines where got and want differ (for the report).
function FirstDifference([byte[]]$got, [byte[]]$want) {
    $utf8 = [System.Text.Encoding]::UTF8
    $g = $utf8.GetString($got) -split "`n"
    $w = $utf8.GetString($want) -split "`n"
    for ($i = 0; $i -lt [Math]::Max($g.Length, $w.Length); $i++) {
        $gl = if ($i -lt $g.Length) { $g[$i] } else { "<end>" }
        $wl = if ($i -lt $w.Length) { $w[$i] } else { "<end>" }
        if ($gl -ne $wl) { return "line $($i + 1):`n  got:      $gl`n  expected: $wl" }
    }
    return "(the same lines; different line endings?)"
}

# Compiles src into exe; gives the compiler's messages, or "" when it worked.
function Build([string]$src, [string]$exe) {
    # ("$_": the lines of standard error as plain text, not as PowerShell error records)
    $msgs = & $cgrc -o $exe $src 2>&1 | ForEach-Object { "$_" } | Out-String
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path $exe)) {
        if (-not $msgs) { $msgs = "cgrc failed" }
        return $msgs
    }
    return ""
}

# CgrConsole.Run starts exe in a process group of its own (CREATE_NEW_PROCESS_GROUP) with its output in a file, sends
# it Ctrl+Break twice (after it says ready, and after it says what it got) and gives its lines and exit code, joined
# with |: "ready|got interrupt|got interrupt|done|exit 3" for tests/std/progs/stops.cgr. ("no console ...": the kit
# runs without a console, which the events need.)
Add-Type -TypeDefinition @'
using System;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
public static class CgrConsole {
    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    struct StartupInfo {
        public int cb; public string reserved, desktop, title;
        public int x, y, xSize, ySize, xChars, yChars, fill, flags;
        public short show, reserved2; public IntPtr reserved3, stdIn, stdOut, stdErr;
    }
    [StructLayout(LayoutKind.Sequential)]
    struct ProcessInfo { public IntPtr process, thread; public int pid, tid; }
    [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    static extern bool CreateProcessW(string app, StringBuilder cmd, IntPtr pa, IntPtr ta, bool inherit, uint flags,
        IntPtr env, string dir, ref StartupInfo si, out ProcessInfo pi);
    [DllImport("kernel32.dll")] static extern bool SetHandleInformation(IntPtr h, uint mask, uint flags);
    [DllImport("kernel32.dll", SetLastError = true)] static extern bool GenerateConsoleCtrlEvent(uint ev, uint group);
    [DllImport("kernel32.dll")] static extern uint WaitForSingleObject(IntPtr h, uint ms);
    [DllImport("kernel32.dll")] static extern bool GetExitCodeProcess(IntPtr h, out uint code);
    [DllImport("kernel32.dll")] static extern bool TerminateProcess(IntPtr h, uint code);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr h);
    [DllImport("kernel32.dll")] static extern uint GetConsoleCP();
    [DllImport("kernel32.dll")] static extern bool AllocConsole();

    static string Lines(string file) {
        try {
            using (var f = new FileStream(file, FileMode.Open, FileAccess.Read, FileShare.ReadWrite | FileShare.Delete))
            using (var r = new StreamReader(f)) {
                return r.ReadToEnd().Replace("\r", "").Trim().Replace("\n", "|");
            }
        } catch (IOException) { return ""; }
    }

    static bool WaitFor(string file, string text, int ms) {
        for (int t = 0; t < ms; t += 50) {
            if (Lines(file).Contains(text)) return true;
            Thread.Sleep(50);
        }
        return false;
    }

    public static string Run(string exe, string outFile) {
        // (a console without a window, as in CI, is a console too: GetConsoleCP is 0 only without one)
        if (GetConsoleCP() == 0 && !AllocConsole()) return "no console, and none could be made";
        using (var f = new FileStream(outFile, FileMode.Create, FileAccess.Write, FileShare.ReadWrite | FileShare.Delete)) {
            IntPtr h = f.SafeFileHandle.DangerousGetHandle();
            SetHandleInformation(h, 1, 1); // inheritable
            var si = new StartupInfo();
            si.cb = Marshal.SizeOf(si);
            si.flags = 0x100; // STARTF_USESTDHANDLES
            si.stdOut = h; si.stdErr = h;
            ProcessInfo pi;
            if (!CreateProcessW(null, new StringBuilder("\"" + exe + "\""), IntPtr.Zero, IntPtr.Zero, true, 0x200,
                    IntPtr.Zero, null, ref si, out pi)) // CREATE_NEW_PROCESS_GROUP
                return "cannot start: error " + Marshal.GetLastWin32Error();
            CloseHandle(pi.thread);
            string result;
            if (!WaitFor(outFile, "ready", 30000)) result = "no ready: " + Lines(outFile);
            else if (!GenerateConsoleCtrlEvent(1, (uint)pi.pid)) result = "no console: GenerateConsoleCtrlEvent: error " + Marshal.GetLastWin32Error();
            else if (!WaitFor(outFile, "got", 10000)) result = "nothing after the first Ctrl+Break: " + Lines(outFile);
            else {
                GenerateConsoleCtrlEvent(1, (uint)pi.pid);
                result = null;
            }
            if (WaitForSingleObject(pi.process, 10000) != 0) {
                TerminateProcess(pi.process, 1);
                WaitForSingleObject(pi.process, 5000);
                if (result == null) result = "did not end: " + Lines(outFile);
            }
            uint code;
            GetExitCodeProcess(pi.process, out code);
            CloseHandle(pi.process);
            if (result == null) result = Lines(outFile) + "|exit " + code;
            return result;
        }
    }
}
'@

# ---------- preparation ----------
Set-Content -Path $log -Value "cgr test kit, $(Get-Date)" -Encoding UTF8
if (-not (Test-Path $cgrc)) { Say "cgrc.exe is missing next to this script"; exit 1 }
# the C compiler: as cgrc chooses it (CC, otherwise gcc)
$ccName = if ($env:CC) { $env:CC } else { "gcc" }
$gcc = Get-Command $ccName -ErrorAction SilentlyContinue
if (-not $gcc) {
    Say "$ccName not found. Install MinGW-w64 (see README-windows.md), for example with MSYS2:"
    Say "  pacman -S mingw-w64-ucrt-x86_64-gcc mingw-w64-ucrt-x86_64-openssl mingw-w64-ucrt-x86_64-zlib"
    Say "and add C:\msys64\ucrt64\bin to PATH (or start this from the MSYS2 UCRT64 shell)."
    exit 1
}
Say ("C compiler: " + $gcc.Source)
Say ((& $ccName --version | Select-Object -First 1) -as [string])
Say ("cgrc: " + $cgrc)
Say ("Windows: " + [System.Environment]::OSVersion.VersionString)
if (Test-Path $work) { Remove-Item -Recurse -Force $work }
New-Item -ItemType Directory -Path $work | Out-Null
New-Item -ItemType Directory -Path (Join-Path $work "bin") | Out-Null
New-Item -ItemType Directory -Path (Join-Path $work "run") | Out-Null
Copy-Item -Recurse (Join-Path $kit "examples") (Join-Path $work "examples")
Copy-Item -Recurse (Join-Path $kit "testrunner") (Join-Path $work "testrunner")
Copy-Item -Recurse (Join-Path $kit "webviewtest") (Join-Path $work "webviewtest")
Copy-Item (Join-Path $kit "wintest.cgr") $work
# the expected output is in English: no translations from the language of Windows
$env:LANG = "C"
$env:LC_ALL = ""
$env:LC_MESSAGES = ""

# ---------- the examples ----------
Say ""
Say "== examples (output compared with the .out file)"
$skip = @{ "programs" = "runs Linux commands (echo, sh, tr, wc); wintest checks running programs on Windows" }
$t0 = Get-Date
# (and the solutions of Advent of Code in examples\aoc<year>, named aoc<year>/dayNN)
$examples = @(Get-ChildItem (Join-Path $work "examples") -Filter *.cgr | Sort-Object Name)
$examples += @(Get-ChildItem (Join-Path $work "examples") -Directory -Filter "aoc*" | Sort-Object Name | ForEach-Object {
    Get-ChildItem $_.FullName -Filter *.cgr | Sort-Object Name })
$examples | ForEach-Object {
    $name = $_.BaseName
    $exeName = $name
    if ($_.Directory.Name -like "aoc*") { $name = $_.Directory.Name + "/" + $_.BaseName; $exeName = $_.Directory.Name + "-" + $_.BaseName }
    if ($Only -and -not $name.Contains($Only)) { return }
    if ($skip.ContainsKey($name)) { Say ("  skip " + $name + " (" + $skip[$name] + ")"); return }
    $exe = [System.IO.Path]::Combine($work, "bin", "$exeName.exe")
    $msgs = Build $_.FullName $exe
    if ($msgs) {
        $lib = NeedsLibrary $msgs
        if ($lib) { Skipped $name $lib $msgs } else { Result $name $false $msgs }
        return
    }
    $r = RunProgram $exe (Join-Path $work "run") 120
    $want = [System.IO.File]::ReadAllBytes([System.IO.Path]::ChangeExtension($_.FullName, ".out"))
    $good = SameBytes $r[1] $want
    $detail = ""
    if (-not $good) { $detail = (FirstDifference $r[1] $want) + "`n" + $r[2] }
    Result $name $good $detail
}
# (webview opens windows for a moment: it needs the WebView2 runtime, which Windows 10 and 11 have)
$dirs = @(@("examples", "modules", "main"), @("examples", "folders", "main"), @("examples", "i18n", "main"), @("examples", "tls", "main"),
          @("examples", "webview", "main"), @("examples", "notes", "main"), @(".", "webviewtest", "wt"), @(".", "webviewtest", "bridge"),
          @(".", "webviewtest", "bindall"), @(".", "webviewtest", "events"), @(".", "webviewtest", "windowing"),
          @(".", "webviewtest", "features"), @(".", "webviewtest", "pdf"), @(".", "webviewtest", "sound"),
          @("examples", "invoice", "main"))
foreach ($d in $dirs) {
    $dir = $d[1]
    if ($Only -and -not $dir.Contains($Only)) { continue }
    $src = [System.IO.Path]::Combine($work, $d[0], $dir, $d[2] + ".cgr")
    $label = $dir + "/" + $d[2]
    $exe = [System.IO.Path]::Combine($work, "bin", $dir + "-" + $d[2] + ".exe")
    $msgs = Build $src $exe
    if ($msgs) {
        $lib = NeedsLibrary $msgs
        if ($lib) { Skipped $label $lib $msgs } else { Result $label $false $msgs }
        continue
    }
    $r = RunProgram $exe ([System.IO.Path]::Combine($work, $d[0], $dir)) 120 "--test"
    $want = [System.IO.File]::ReadAllBytes([System.IO.Path]::Combine($work, $d[0], $dir, $d[2] + ".out"))
    $good = SameBytes $r[1] $want
    $detail = ""
    if (-not $good) { $detail = (FirstDifference $r[1] $want) + "`n" + $r[2] }
    Result $label $good $detail
}
Say ("  (" + [int]((Get-Date) - $t0).TotalSeconds + " seconds)")

# ---------- wintest ----------
if (-not $Only) {
    Say ""
    Say "== wintest (files, programs, time, coroutines, workers, network, TLS, gzip, WebSockets, crypto on Windows)"
    $exe = [System.IO.Path]::Combine($work, "bin", "wintest.exe")
    $msgs = Build (Join-Path $work "wintest.cgr") $exe
    if ($msgs -and (NeedsLibrary $msgs)) {
        Skipped "wintest" (NeedsLibrary $msgs) $msgs
        Say "         (wintest checks most of what is different on Windows: install the library and run the kit again)"
    } elseif ($msgs) {
        Result "wintest builds" $false $msgs
    } else {
        $uni = "$([char]0xFC)n$([char]0xEF)code"     # ünïcode (kept out of this file: Windows PowerShell reads it as ANSI)
        Push-Location (Join-Path $work "run")
        $lines = & $exe "with space" $uni 2>&1
        $code = $LASTEXITCODE
        Pop-Location
        foreach ($l in $lines) { Say ("    " + $l) }
        Result "wintest" ($code -eq 0) ("exit code " + $code + " (the number of failed checks)")
    }

    # ---------- sql (when a database is named) ----------
    Say ""
    Say "== sql (PostgreSQL and MariaDB, when CGR_TEST_POSTGRES or CGR_TEST_MARIADB names a database)"
    $sqlexe = [System.IO.Path]::Combine($work, "bin", "sqltest.exe")
    foreach ($envname in @("CGR_TEST_POSTGRES", "CGR_TEST_MARIADB")) {
        $addr = [System.Environment]::GetEnvironmentVariable($envname)
        if (-not $addr) { Say ("  (" + $envname + " is not set: skipped)"); continue }
        if (-not (Test-Path $sqlexe)) {
            $msgs = Build (Join-Path $kit "sqltest.cgr") $sqlexe
            if ($msgs) { Result "sqltest builds" $false $msgs; break }
        }
        $r = RunProgram $sqlexe $work 120 $addr
        $want = [System.IO.File]::ReadAllBytes((Join-Path $kit "sqltest.out"))
        $good = SameBytes $r[1] $want
        $detail = ""
        if (-not $good) { $detail = (FirstDifference $r[1] $want) + "`n" + $r[2] }
        Result ("sql " + $envname) $good $detail
    }
    # the extensive tests of tests/sql (types, placeholders, rows, transactions, connections, TLS, large values)
    if ($env:CGR_TEST_POSTGRES -or $env:CGR_TEST_MARIADB) {
        Copy-Item -Recurse (Join-Path $kit "sqltests") (Join-Path $work "sqltests")
        $lines = & $cgrc test -v (Join-Path $work "sqltests") 2>&1
        $code = $LASTEXITCODE
        foreach ($l in $lines) { Say ("    " + $l) }
        Result "sql: cgrc test sqltests" ($code -eq 0) ("exit code " + $code)
    }

    # ---------- the extensive suites of tests/lang and tests/std (on request: CGR_TEST_EXTENSIVE=1) ----------
    if ($env:CGR_TEST_EXTENSIVE) {
        Say ""
        Say "== tests/lang and tests/std (CGR_TEST_EXTENSIVE is set)"
        $savedPath = $env:PATH
        $env:PATH = $kit + ";" + $env:PATH
        foreach ($suite in @("lang", "std")) {
            # (in work\tests\<suite>, so that ../../examples is work\examples, as in the source tree)
            New-Item -ItemType Directory -Path (Join-Path $work "tests") -Force | Out-Null
            Copy-Item -Recurse (Join-Path $kit ("tests\" + $suite)) (Join-Path $work ("tests\" + $suite))
            $lines = & $cgrc test -timeout 10m (Join-Path $work ("tests\" + $suite)) 2>&1
            $code = $LASTEXITCODE
            foreach ($l in $lines) { Say ("    " + $l) }
            Result ("cgrc test tests/" + $suite) ($code -eq 0) ("exit code " + $code)
        }
        $env:PATH = $savedPath
    }

    # ---------- os.Command.terminal (ConPTY), from tests/std ----------
    Say ""
    Say "== a program in a pseudo-console (os.Command.terminal: testProcessTerminal of tests/std)"
    $stdtests = Join-Path $work "tests\std"
    if (-not (Test-Path $stdtests)) {
        New-Item -ItemType Directory -Path (Join-Path $work "tests") -Force | Out-Null
        Copy-Item -Recurse (Join-Path $kit "tests\std") $stdtests
    }
    $lines = & $cgrc test -v -timeout 5m -run ProcessTerminal $stdtests 2>&1
    $code = $LASTEXITCODE
    foreach ($l in $lines) { Say ("    " + $l) }
    $ran = ($lines | Out-String) -match "--- PASS: testProcessTerminal"
    Result "os.Command.terminal (ConPTY)" ($code -eq 0 -and $ran) ("exit code " + $code)

    # ---------- cgrc test ----------
    Say ""
    Say "== cgrc test (tests in a _test.cgr file; testing.catch without fork)"
    $lines = & $cgrc test -v (Join-Path $work "testrunner") 2>&1
    $code = $LASTEXITCODE
    foreach ($l in $lines) { Say ("    " + $l) }
    Result "cgrc test" ($code -eq 0) ("exit code " + $code)

    # ---------- cgrc app ----------
    Say ""
    Say "== cgrc app (new project, doctor, release build with icon and version information)"
    $appdir = Join-Path $work "kitapp"
    $lines = & $cgrc app new -title "Kit App" $appdir 2>&1 | Out-String
    Result "cgrc app new" ($LASTEXITCODE -eq 0 -and (Test-Path (Join-Path $appdir "frontend\bindings.js"))) $lines
    $lines = & $cgrc app doctor 2>&1 | Out-String
    foreach ($l in ($lines -split "`n")) { if ($l.Trim()) { Say ("    " + $l.TrimEnd()) } }
    $lines = & $cgrc app build $appdir 2>&1 | Out-String
    $exe = Join-Path $appdir "build\kitapp.exe"
    Result "cgrc app build" ($LASTEXITCODE -eq 0 -and (Test-Path $exe)) $lines
    if (Test-Path $exe) {
        $vi = (Get-Item $exe).VersionInfo
        Result "the program has its version information" ($vi.ProductName -eq "Kit App" -and $vi.ProductVersion -eq "1.0.0") ($vi | Out-String)
        Say ("    (try it: " + $exe + " ; and cgrc app dev in " + $appdir + ")")
    }
    # a Vite frontend (needs Node.js and npm, and the npm registry)
    if (Get-Command npm -ErrorAction SilentlyContinue) {
        $vitedir = Join-Path $work "kitvite"
        $lines = & $cgrc app new -template vite $vitedir 2>&1 | Out-String
        Result "cgrc app new -template vite" ($LASTEXITCODE -eq 0 -and (Test-Path (Join-Path $vitedir "frontend\vite.config.js"))) $lines
        $lines = & $cgrc app build $vitedir 2>&1 | Out-String
        $vexe = Join-Path $vitedir "build\kitvite.exe"
        Result "cgrc app build with npm run build" ($LASTEXITCODE -eq 0 -and (Test-Path $vexe) -and (Test-Path (Join-Path $vitedir "frontend\dist\assets"))) $lines
        Say ("    (try it: " + $vexe + " ; and cgrc app dev in " + $vitedir + ": edit frontend\src\style.css while it runs)")
    } else {
        Say "    (no npm: the Vite template is not tried)"
    }

    # ---------- the GUI designer ----------
    if (Test-Path (Join-Path $kit "designer")) {
        Say ""
        Say "== cgr GUI Designer (its tests; with npm also built with cgrc app build)"
        Copy-Item -Recurse (Join-Path $kit "designer") (Join-Path $work "designer")
        $designer = Join-Path $work "designer"
        # its tests make a project and check that it compiles: with this cgrc on the PATH
        $savedPath = $env:PATH
        $env:PATH = $kit + ";" + $env:PATH
        Push-Location $designer
        $lines = & $cgrc test ./... 2>&1
        $code = $LASTEXITCODE
        Pop-Location
        foreach ($l in $lines) { Say ("    " + $l) }
        Result "designer: cgrc test ./..." ($code -eq 0) ("exit code " + $code)
        if (Get-Command npm -ErrorAction SilentlyContinue) {
            $lines = & $cgrc app build $designer 2>&1 | Out-String
            $dexe = Join-Path $designer "build\cgr-gui-designer.exe"
            Result "designer: cgrc app build" ($LASTEXITCODE -eq 0 -and (Test-Path $dexe)) $lines
            Say ("    (try it: " + $dexe + " ; New makes a project, F5 runs it with cgrc app dev, which needs cgrc.exe on the PATH)")
        }
        $env:PATH = $savedPath
    }

    # ---------- a build in parts (as cgrc app dev builds) ----------
    Say ""
    Say "== builds in parts (cgrc -parts: object files per module, as cgrc app dev)"
    foreach ($name in @("maps", "interfaces", "sets", "workers", "coroutines", "files", "equality")) {
        $src = Join-Path (Join-Path $work "examples") "$name.cgr"
        if (-not (Test-Path $src)) { continue }
        $exe = [System.IO.Path]::Combine($work, "bin", "parts_$name.exe")
        $msgs = & $cgrc -parts -o $exe $src 2>&1 | ForEach-Object { "$_" } | Out-String
        if ($LASTEXITCODE -ne 0 -or -not (Test-Path $exe)) { Result "parts: $name" $false $msgs; continue }
        $r = RunProgram $exe (Join-Path $work "run") 120
        $want = [System.IO.File]::ReadAllBytes([System.IO.Path]::ChangeExtension($src, ".out"))
        $good = SameBytes $r[1] $want
        $detail = ""
        if (-not $good) { $detail = (FirstDifference $r[1] $want) + "`n" + $r[2] }
        Result "parts: $name" $good $detail
    }
    $wv = [System.IO.Path]::Combine($work, "examples", "webview", "main.cgr")
    if (Test-Path $wv) {
        $exe = [System.IO.Path]::Combine($work, "bin", "parts_webview.exe")
        $msgs = & $cgrc -parts -o $exe $wv 2>&1 | ForEach-Object { "$_" } | Out-String
        Result "parts: webview (built)" ($LASTEXITCODE -eq 0 -and (Test-Path $exe)) $msgs
    }

    # ---------- C libraries ----------
    Say ""
    Say "== C libraries (extern blocks: the math library and a C file next to the program)"
    $clib = [System.IO.Path]::Combine($work, "examples", "clib", "main.cgr")
    if (Test-Path $clib) {
        $want = [System.IO.File]::ReadAllBytes([System.IO.Path]::ChangeExtension($clib, ".out"))
        foreach ($mode in @("one file", "parts")) {
            $exe = [System.IO.Path]::Combine($work, "bin", "clib_" + $mode.Replace(" ", "_") + ".exe")
            if ($mode -eq "parts") {
                $msgs = & $cgrc -parts -o $exe $clib 2>&1 | ForEach-Object { "$_" } | Out-String
            } else {
                $msgs = & $cgrc -o $exe $clib 2>&1 | ForEach-Object { "$_" } | Out-String
            }
            if ($LASTEXITCODE -ne 0 -or -not (Test-Path $exe)) { Result "clib ($mode)" $false $msgs; continue }
            $r = RunProgram $exe (Join-Path $work "run") 60
            $good = SameBytes $r[1] $want
            $detail = ""
            if (-not $good) { $detail = (FirstDifference $r[1] $want) + "`n" + $r[2] }
            Result "clib ($mode)" $good $detail
        }
    }

    # ---------- Ctrl+Break and os.stopSignals ----------
    Say ""
    Say "== stop signals (os.stopSignals: Ctrl+Break to a program in a process group of its own)"
    $stops = [System.IO.Path]::Combine($kit, "tests", "std", "progs", "stops.cgr")
    if (Test-Path $stops) {
        $exe = [System.IO.Path]::Combine($work, "bin", "stops.exe")
        $msgs = Build $stops $exe
        if ($msgs) {
            Result "stop signals (built)" $false $msgs
        } else {
            $out = [System.IO.Path]::Combine($work, "run", "stops.txt")
            $r = [CgrConsole]::Run($exe, $out)
            if ($r.StartsWith("no console")) {
                $script:skipped++
                $script:skips += "stop signals"
                Say "  skip stop signals ($r)"
            } else {
                Result "stop signals (Ctrl+Break twice: the program sees it and ends itself)" ($r -eq "ready|got interrupt|got interrupt|done|exit 3") $r
            }
        }
    }

    # ---------- cgrc fmt and doc ----------
    Say ""
    Say "== tools"
    $lines = & $cgrc fmt -l (Join-Path $work "examples") 2>&1 | Out-String
    Result "cgrc fmt -l (examples are formatted)" ($LASTEXITCODE -eq 0 -and -not $lines.Trim()) $lines
    $lines = & $cgrc doc strings.split 2>&1 | Out-String
    Result "cgrc doc" ($lines.Contains("func split")) $lines
}

# ---------- summary ----------
Say ""
Say ("$script:passed passed, $script:failed failed, $script:skipped skipped")
if ($script:failed -gt 0) { Say ("failed: " + ($script:failures -join ", ")) }
if ($script:skipped -gt 0) {
    Say ("skipped: " + ($script:skips -join ", "))
    Say "(they need zlib or OpenSSL for the gcc that cgrc uses: cgrc app doctor says how to get them)"
}
Say ("(written to " + $log + "; the programs are in " + $work + ")")
exit $script:failed
