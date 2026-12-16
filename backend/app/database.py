from collections.abc import Generator

from sqlalchemy import create_engine
from sqlalchemy.orm import Session, sessionmaker

from app.config import settings


def make_session_factory(database_url: str | None = None) -> sessionmaker[Session]:
    url = database_url or settings().database_url
    kwargs = {"check_same_thread": False} if url.startswith("sqlite") else {}
    engine = create_engine(url, pool_pre_ping=True, connect_args=kwargs)
    return sessionmaker(bind=engine, autoflush=False, expire_on_commit=False)


SessionLocal = make_session_factory()


def get_session() -> Generator[Session, None, None]:
    session = SessionLocal()
    try:
        yield session
    finally:
        session.close()
