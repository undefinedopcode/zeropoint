# The parser, in the new engine

`parser`, `ast`, `token`, `file` and `unistring` under web/internal/js
are copies of the fork's (web/internal/sobek, MIT: LICENSE here) as of
zeropoint 22a06d7, with import paths rewritten. The new engine owns them
from here: parser fixes made in the fork should be made here too while
both engines are in use.
