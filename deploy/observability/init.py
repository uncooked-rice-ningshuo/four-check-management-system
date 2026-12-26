"""Create local configuration once, without echoing credentials."""
import getpass
import os
from pathlib import Path
import re

base = Path(__file__).resolve().parent
email = input("管理员邮箱（使用常规有效域名） ").strip()
if not re.fullmatch(r"[a-zA-Z0-9._+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,6}", email):
    raise SystemExit("请核对管理员邮箱")
password = getpass.getpass("管理员密码（16 位以上，含大小写、数字和符号） ")
if not re.fullmatch(r"[A-Za-z0-9!_+=.@%-]{16,64}", password) or not all(
    re.search(rule, password) for rule in ("[A-Z]", "[a-z]", "[0-9]", "[^a-zA-Z0-9]")
):
    raise SystemExit("请使用 16～64 位密码，符号可选 !_+=.@%-")
if password != getpass.getpass("再次输入密码 "):
    raise SystemExit("两次输入不同")
os.umask(0o077)
with (base / ".env").open("x") as out:
    out.write(f"ZO_ROOT_USER_EMAIL={email}\nZO_ROOT_USER_PASSWORD={password}\nINGEST_AUTH=\n")
