"""Initial Node registry and audit event schema."""
from alembic import op
import sqlalchemy as sa

revision = "0001_nodes_audit"
down_revision = None
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.create_table(
        "nodes",
        sa.Column("id", sa.String(length=36), primary_key=True),
        sa.Column("name", sa.String(length=80), nullable=False, unique=True),
        sa.Column("agent_url", sa.String(length=500), nullable=False),
        sa.Column("agent_token_ciphertext", sa.Text(), nullable=False),
        sa.Column("enabled", sa.Boolean(), nullable=False, server_default=sa.true()),
        sa.Column("created_at", sa.DateTime(timezone=True), nullable=False),
    )
    op.create_table(
        "audit_events",
        sa.Column("id", sa.String(length=36), primary_key=True),
        sa.Column("created_at", sa.DateTime(timezone=True), nullable=False),
        sa.Column("actor", sa.String(length=80), nullable=False),
        sa.Column("node_id", sa.String(length=36), sa.ForeignKey("nodes.id", ondelete="SET NULL"), nullable=True),
        sa.Column("action", sa.String(length=100), nullable=False),
        sa.Column("resource", sa.String(length=255), nullable=True),
        sa.Column("outcome", sa.String(length=16), nullable=False),
        sa.Column("details", sa.JSON(), nullable=False),
        sa.Column("error_summary", sa.String(length=500), nullable=True),
    )
    op.create_index("ix_audit_events_node_created", "audit_events", ["node_id", "created_at"])


def downgrade() -> None:
    op.drop_index("ix_audit_events_node_created", table_name="audit_events")
    op.drop_table("audit_events")
    op.drop_table("nodes")
