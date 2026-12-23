import gzip
import io
import json
from pathlib import Path
import re
import tarfile
from tempfile import NamedTemporaryFile
from threading import Lock
import zlib


ARCHIVE_NAME = "cases.tar.gz"


def case_filename(case):
    prefix = "humanlike-" if case.get("variant") == "humanlike" else ""
    name = re.sub(r"[^\w.-]+", "_", case["task"])[:64]
    return f"{prefix}{case['id']:02d}-{name}.json"


class CaseArchive:
    """One archive per run. Workers share immutable snapshots and a single writer."""

    def __init__(self, directory: Path, *, create=False):
        self.path = directory / ARCHIVE_NAME
        self._lock = Lock()
        self._entries = {}
        if create:
            if self.path.exists():
                raise FileExistsError(f"Refusing to overwrite {self.path}")
            self._write(self._entries)
        else:
            self._load()

    def _load(self):
        if not self.path.is_file():
            raise FileNotFoundError(f"Missing {self.path}. For a Git LFS report, run git lfs pull.")
        with self.path.open("rb") as source:
            if source.peek(64).startswith(b"version https://git-lfs.github.com/spec/"):
                raise ValueError(f"{self.path} is a Git LFS pointer. Run git lfs pull to download the archive.")
            try:
                with gzip.GzipFile(fileobj=source, mode="rb") as stream:
                    with tarfile.open(fileobj=stream, mode="r:") as archive:
                        for item in archive:
                            if not item.isfile() or not re.fullmatch(r"cases/[\w.-]+\.json", item.name):
                                raise ValueError(f"Unexpected archive member: {item.name}")
                            name = item.name.removeprefix("cases/")
                            if name in self._entries:
                                raise ValueError(f"Duplicate archive member: {item.name}")
                            with archive.extractfile(item) as member:
                                self._entries[name] = member.read()
                    # tarfile stops at the end marker before gzip verifies the checksum.
                    while stream.read(65536):
                        pass
            except (tarfile.TarError, gzip.BadGzipFile, EOFError, zlib.error) as error:
                raise ValueError(f"Invalid archive {self.path}: {error}") from error

    def get(self, case):
        with self._lock:
            data = self._entries.get(case_filename(case))
        return json.loads(data) if data is not None else None

    def reports(self):
        with self._lock:
            snapshot = sorted(self._entries.items())
        for name, data in snapshot:
            report = json.loads(data)
            if case_filename(report) != name:
                raise ValueError(f"Case does not match archive member {name}")
            yield report

    def save(self, *reports):
        updates = {case_filename(report): (json.dumps(report, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
                   for report in reports}
        with self._lock:
            entries = self._entries | updates
            if entries != self._entries:
                self._write(entries)
                self._entries = entries

    def _write(self, entries):
        temporary = NamedTemporaryFile(dir=self.path.parent, suffix=".tmp", delete=False)
        try:
            with temporary, gzip.GzipFile(filename="", fileobj=temporary, mode="wb", mtime=0, compresslevel=5) as stream:
                with tarfile.open(fileobj=stream, mode="w") as archive:
                    for name, data in sorted(entries.items()):
                        item = tarfile.TarInfo(f"cases/{name}")
                        item.size = len(data)
                        archive.addfile(item, io.BytesIO(data))
            Path(temporary.name).replace(self.path)
        finally:
            Path(temporary.name).unlink(missing_ok=True)
