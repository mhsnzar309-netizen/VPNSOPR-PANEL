from alembic import op
import sqlalchemy as sa

revision = "0002_studio"
down_revision = "0001_nodes_audit"


def upgrade():
    op.create_table("studio", sa.Column("id", sa.String(36), primary_key=True),
                    sa.Column("owner", sa.String(36), nullable=False),
                    sa.Column("kind", sa.String(16), nullable=False),
                    sa.Column("name", sa.String(80), nullable=False),
                    sa.Column("value", sa.Text(), nullable=False))
    op.create_index("ix_studio_owner", "studio", ["owner"])


def downgrade():
    op.drop_table("studio")
