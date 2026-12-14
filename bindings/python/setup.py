"""Build a platform wheel from the monorepo's C library for ctypes."""
import os
from pathlib import Path
import re
import subprocess

from setuptools import setup
from setuptools.command.build_py import build_py
from setuptools.command.bdist_wheel import bdist_wheel

ROOT = Path(__file__).resolve().parents[2]


def release_version():
    tag = os.environ.get("CFX_VERSION_TAG")
    if not tag:
        try:
            tag = subprocess.check_output(
                ["git", "describe", "--tags", "--exact-match", "--match", "v[0-9]*"],
                cwd=ROOT, text=True, stderr=subprocess.DEVNULL
            ).strip()
        except (OSError, subprocess.CalledProcessError):
            return "0.0.0.dev0"
    return tag[1:] if re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag) else "0.0.0.dev0"


class NativeBuild(build_py):
    def run(self):
        super().run()
        build = Path(self.get_finalized_command("build").build_temp).resolve()
        package = Path(self.build_lib).resolve() / "cfx"
        version = self.distribution.get_version()
        subprocess.run(["cmake", "-S", str(ROOT / "c"), "-B", str(build),
                        "-DBUILD_SHARED_LIBS=ON", "-DBUILD_TESTING=OFF",
                        "-DCMAKE_BUILD_TYPE=Release"], check=True)
        subprocess.run(["cmake", "--build", str(build), "--config", "Release"], check=True)
        libraries = [f for f in build.rglob("*") if f.name in
                     {"libcfx.so", "libcfx.dylib", "cfx.dll", "libcfx.dll"}]
        if len(libraries) != 1:
            raise RuntimeError(f"Expected one CFX library, found {libraries}")
        target = package / "_native"
        target.mkdir(exist_ok=True)
        self.copy_file(str(libraries[0]), str(target))
        (package / "_version_generated.py").write_text(f"VERSION = {version!r}\n")


class NativeWheel(bdist_wheel):
    def finalize_options(self):
        super().finalize_options()
        self.root_is_pure = False

    def get_tag(self):
        return "py3", "none", super().get_tag()[2]


setup(version=release_version(), cmdclass={"build_py": NativeBuild, "bdist_wheel": NativeWheel})
