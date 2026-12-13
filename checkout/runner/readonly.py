"""Linux cell permissions for protected paths."""
import os
import pathlib
import stat
import sys


def protect(cell, patterns):
    cell = pathlib.Path(cell)
    work = cell / 'work'
    group = cell.stat().st_gid
    protected = set()
    for pattern in patterns.splitlines():
        if pattern.endswith('/**'):
            path = work / pattern[:-3]
            if path.exists():
                protected.update((path, *path.rglob('*')))
        else:
            protected.update(work.glob(pattern))

    # generate/main.go writes feature wiring, missing contracts.go, and service wiring.
    generated = set(work.glob('checkout/arms/b/features/*/zz_generated.go'))
    generated.add(work / 'checkout/arms/b/service/zz_generated.go')
    protected.difference_update(generated)
    parents = set()
    for path in protected:
        if path.is_symlink():
            raise ValueError(f'protected path is a symlink: {path}')
        os.chown(path, 0, 0)
        mode = stat.S_IMODE(path.stat().st_mode) | 0o444
        if path.is_dir():
            mode |= 0o111
        # Root owns the path and only root may write it: the agent's user cannot. A copy that the agent makes (way A's
        # and way B+'s loops copy their .opencode/ and AGENTS.md each phase) belongs to the agent and stays writable,
        # because cp gives the copy the source's mode bits (way A's designer, #1514).
        path.chmod((mode | 0o200) & ~0o022)
        for parent in path.parents:
            if parent not in protected:
                parents.add(parent)
            if parent == cell:
                break

    # Sticky, root-owned parents prevent unlink/rename while allowing new feature and build files.
    for parent in parents:
        os.chown(parent, 0, group)
        parent.chmod(0o1770)


if __name__ == '__main__':
    if sys.argv[1] == 'protect':
        protect(*sys.argv[2:4])
    else:
        sys.exit('expected protect')
