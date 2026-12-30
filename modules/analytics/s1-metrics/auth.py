import base64
from uuid import UUID

import jwt
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from fastapi import HTTPException, Request


def parse_public_key(value: str) -> Ed25519PublicKey:
    try:
        raw = base64.b64decode(value, validate=True)
        return Ed25519PublicKey.from_public_bytes(raw)
    except ValueError as exc:
        raise ValueError(
            "JWT_PUBLIC_KEY must contain a base64-encoded 32-byte Ed25519 public key"
        ) from exc


def authenticated_id(request: Request) -> UUID:
    token = request.cookies.get("s1_token")
    if token:
        try:
            claims = jwt.decode(
                token,
                request.app.state.jwt_public_key,
                algorithms=["EdDSA"],
                options={"require": ["exp", "sub"]},
            )
            identity = UUID(claims["sub"])
            if identity.int:
                return identity
        except (
            jwt.InvalidTokenError,
            ValueError,
            TypeError,
            AttributeError,
            OverflowError,
        ):
            pass
    raise HTTPException(401, "Требуется вход")
