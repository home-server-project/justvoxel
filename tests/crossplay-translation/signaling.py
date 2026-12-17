"""Use the same transport and signaling checks as the appliance."""
from pathlib import Path
import runpy

_checks = runpy.run_path(str(Path(__file__).resolve().parents[2]/'mjust/libexec/managed-crossplay-signaling.py'))
transport = _checks['transport']
udp_bound = _checks['udp_bound']
validate_join = _checks['validate_join']
join = _checks['join']
