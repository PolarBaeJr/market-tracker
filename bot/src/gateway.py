"""Minimal Discord Gateway client. Keeps the bot showing as Online in member
lists. We don't subscribe to events — slash commands arrive via HTTP, not
the gateway. The only job here is presence.

Single non-stdlib dep: `websockets`.
"""

from __future__ import annotations

import asyncio
import json
import logging
import os
import random
import sys

import websockets  # type: ignore


log = logging.getLogger("gateway")

GATEWAY_URL = "wss://gateway.discord.gg/?v=10&encoding=json"

OP_DISPATCH = 0
OP_HEARTBEAT = 1
OP_IDENTIFY = 2
OP_RECONNECT = 7
OP_INVALID_SESSION = 9
OP_HELLO = 10
OP_HEARTBEAT_ACK = 11


class Gateway:
    def __init__(self, token: str):
        self.token = token
        self.seq: int | None = None
        self.interval = 41.25  # default, overwritten by HELLO

    async def _heartbeat(self, ws) -> None:
        # First heartbeat: random offset to avoid thundering herd against
        # Discord (per Discord docs).
        await asyncio.sleep(self.interval * random.random())
        while True:
            await ws.send(json.dumps({"op": OP_HEARTBEAT, "d": self.seq}))
            await asyncio.sleep(self.interval)

    async def _identify(self, ws) -> None:
        await ws.send(json.dumps({
            "op": OP_IDENTIFY,
            "d": {
                "token": self.token,
                "intents": 0,  # presence-only; no event subscriptions needed
                "properties": {
                    "os": "linux",
                    "browser": "market-tracker",
                    "device": "market-tracker",
                },
                "presence": {
                    "status": "online",
                    "activities": [{"name": "the market", "type": 3}],
                    "afk": False,
                },
            },
        }))

    async def _session(self) -> None:
        async with websockets.connect(GATEWAY_URL, max_size=2**20) as ws:
            hello = json.loads(await ws.recv())
            if hello.get("op") != OP_HELLO:
                raise RuntimeError(f"expected HELLO, got {hello}")
            self.interval = hello["d"]["heartbeat_interval"] / 1000.0
            log.info("connected; heartbeat every %.1fs", self.interval)
            await self._identify(ws)
            hb = asyncio.create_task(self._heartbeat(ws))
            try:
                async for raw in ws:
                    msg = json.loads(raw)
                    op = msg.get("op")
                    if op == OP_DISPATCH:
                        if msg.get("s") is not None:
                            self.seq = msg["s"]
                        if msg.get("t") == "READY":
                            user = (msg.get("d") or {}).get("user") or {}
                            log.info("READY as %s#%s",
                                     user.get("username"), user.get("discriminator"))
                    elif op == OP_HEARTBEAT:
                        await ws.send(json.dumps({"op": OP_HEARTBEAT, "d": self.seq}))
                    elif op == OP_HEARTBEAT_ACK:
                        pass
                    elif op == OP_RECONNECT:
                        log.info("server requested reconnect")
                        return
                    elif op == OP_INVALID_SESSION:
                        log.warning("invalid session; resetting")
                        await asyncio.sleep(5)
                        return
            finally:
                hb.cancel()
                try:
                    await hb
                except (asyncio.CancelledError, Exception):
                    pass

    async def run(self) -> None:
        backoff = 1.0
        while True:
            try:
                await self._session()
                backoff = 1.0
            except Exception as exc:
                log.warning("gateway loop: %s", exc)
            await asyncio.sleep(backoff)
            backoff = min(60.0, backoff * 2)


def main() -> None:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(name)s] %(message)s")
    token = os.environ.get("DISCORD_BOT_TOKEN", "").strip()
    if not token:
        log.warning("DISCORD_BOT_TOKEN not set; gateway idle.")
        import time
        while True:
            time.sleep(3600)
    asyncio.run(Gateway(token).run())


if __name__ == "__main__":
    main()
