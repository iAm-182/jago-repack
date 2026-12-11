#!/usr/bin/env python3
"""
repack_ova.py - repack a password-protected multi-part archive (OVA/zip/rar/7z)
into a NEW archive with your own fresh password.

Examples:
  python repack_ova.py --parts E:\\dl\\appliance.zip --old-password vendorpass --out E:\\dist\\appliance.7z
  python repack_ova.py --parts E:\\dl\\appliance.zip --old-password vendorpass --out E:\\dist\\appliance.7z --split 2g
  python repack_ova.py --parts E:\\dl\\appliance.001 --old-password vendorpass --out E:\\dist\\appliance.zip --zip

Part naming:
  * split zip  : app.z01 app.z02 ... app.zip  -> pass app.zip (all parts in one folder)
  * 7z volumes : app.001 app.002 ...         -> pass app.001
  * rar parts  : app.part1.rar ...           -> pass app.part1.rar

Notes:
  * Extraction needs temp space roughly equal to the extracted size;
    use --tmpdir to extract on a drive with enough room.
  * An archive password is symmetric: whoever knows it can extract forever.
    "One-time / one person only" is a DELIVERY property, not an archive
    property. Send the generated password through a one-time secret link
    (OneTimeSecret / Yopass / PrivateBin), or better, encrypt for one person
    with age/gpg instead of a password.
"""

import argparse
import re
import secrets
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

SZ_CANDIDATES = (
    "7z",
    "7za",
    "7zz",
    r"C:\Program Files\7-Zip\7z.exe",
    r"C:\Program Files (x86)\7-Zip\7z.exe",
)


def find_7z():
    for c in SZ_CANDIDATES:
        p = shutil.which(c)
        if p:
            return p
    sys.exit("error: 7-Zip not found. Install 7-Zip or put 7z.exe in PATH.")


def run(cmd, cwd=None, quiet=False):
    line = " ".join(f'"{c}"' if " " in str(c) else str(c) for c in cmd)
    if not quiet:
        print(f"+ {line}", flush=True)
    p = subprocess.run([str(c) for c in cmd], cwd=cwd, text=True,
                       capture_output=quiet)
    if p.returncode != 0:
        if quiet:
            print((p.stdout or "") + (p.stderr or ""))
        sys.exit(f"error: command failed (exit {p.returncode}): {line}")


def gen_password(nbytes=18):
    return secrets.token_urlsafe(nbytes)


def copy_to_clipboard(text):
    try:
        if sys.platform == "win32":
            subprocess.run("clip", input=text.encode(), shell=True, check=True)
            return True
        if sys.platform == "darwin":
            subprocess.run("pbcopy", input=text.encode(), check=True)
            return True
        subprocess.run(["xclip", "-selection", "clipboard"],
                       input=text.encode(), check=True)
        return True
    except Exception:
        return False


def resolve_main_part(p):
    # .z01/.z02... -> the trailing .zip
    if re.fullmatch(r"\.z\d+", p.suffix.lower()):
        cand = p.with_suffix(".zip")
        if cand.is_file():
            return cand
    return p


def main():
    ap = argparse.ArgumentParser(
        description="Repack a password-protected multi-part archive with a fresh password.")
    ap.add_argument("--parts", required=True,
                    help="main part: .zip (split zip), FIRST .001 (volumes) or .part1.rar")
    ap.add_argument("--old-password", default=None,
                    help="password of the original archive (omit if it has none)")
    ap.add_argument("--out", required=True, help="output archive path, e.g. E:\\dist\\myova.7z")
    ap.add_argument("--new-password", default=None,
                    help="use this password instead of generating one")
    ap.add_argument("--zip", action="store_true",
                    help="write an AES-256 .zip instead of .7z")
    ap.add_argument("--split", default=None,
                    help="split output into volumes, e.g. 2g or 500m")
    ap.add_argument("--tmpdir", default=None,
                    help="extract here (needs space for the extracted size)")
    ap.add_argument("--password-file", default=None,
                    help="ALSO write the new password to this file")
    ap.add_argument("--no-clip", action="store_true",
                    help="do not copy the password to the clipboard")
    ap.add_argument("--keep-temp", action="store_true",
                    help="keep the extracted files")
    args = ap.parse_args()

    sz = find_7z()
    main_part = resolve_main_part(Path(args.parts))
    if not main_part.is_file():
        sys.exit(f"error: part not found: {main_part}")
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)

    newpass = args.new_password or gen_password()

    base_tmp = Path(args.tmpdir) if args.tmpdir else None
    if base_tmp:
        base_tmp.mkdir(parents=True, exist_ok=True)
    work = Path(tempfile.mkdtemp(prefix="repack_",
                                dir=str(base_tmp) if base_tmp else None))

    # rough free-space check
    stem = main_part.name.rsplit(".", 1)[0]
    total_parts = 0
    for sib in main_part.parent.glob(stem + ".*"):
        try:
            total_parts += sib.stat().st_size
        except OSError:
            pass
    free = shutil.disk_usage(work).free
    if total_parts and free < total_parts * 1.2:
        print(f"warning: only {free / 2**30:.1f} GiB free on {work}, parts total "
              f"{total_parts / 2**30:.1f} GiB - extraction may need more space (use --tmpdir)")

    try:
        print(f"[1/3] extracting {main_part.name} ...", flush=True)
        cmd = [sz, "x", str(main_part), f"-o{work}", "-y"]
        if args.old_password:
            cmd.append(f"-p{args.old_password}")
        run(cmd)

        print(f"[2/3] packing into {out.name} ...", flush=True)
        if args.zip:
            pack = [sz, "a", "-tzip", "-mem=AES256", f"-p{newpass}", "-mx=1", "-y"]
        else:
            pack = [sz, "a", "-t7z", "-mhe=on", f"-p{newpass}", "-mx=1", "-y"]
        if args.split:
            pack.append(f"-v{args.split}")
        pack += [str(out), "*"]
        run(pack, cwd=work)

        print("[3/3] verifying the new archive ...")
        target = Path(str(out) + ".001") if args.split else out
        run([sz, "t", f"-p{newpass}", str(target)], quiet=True)
    finally:
        if args.keep_temp:
            print(f"extracted files kept in: {work}")
        else:
            shutil.rmtree(work, ignore_errors=True)

    print()
    print("=== DONE ===")
    print(f"archive : {out}" + (" (+ volumes .001, .002, ...)" if args.split else ""))
    print(f"password: {newpass}")
    if args.password_file:
        Path(args.password_file).write_text(newpass + "\n", encoding="utf-8")
        print(f"saved   : {args.password_file}")
    if not args.no_clip and copy_to_clipboard(newpass):
        print("password copied to clipboard")
    print()
    print("one-time / one-person delivery (archive passwords are reusable by design):")
    print("  * send the password via a one-time secret link (OneTimeSecret, Yopass,")
    print("    PrivateBin) so it burns after the first view")
    print("  * or skip passwords entirely: age -r <their-pubkey> ... or")
    print("    gpg --encrypt --recipient them")


if __name__ == "__main__":
    main()
