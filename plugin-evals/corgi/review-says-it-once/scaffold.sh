#!/usr/bin/env bash
source "$(dirname "$0")/../_fixtures/common.sh"

start_repo
printf '.pr/\n' >> .git/info/exclude
write_base
python3 - <<'PY'
from pathlib import Path

path = Path("api/app/store.py")
source = path.read_text()
source = source.replace(
    '    {"id": "o-3", "user_id": "u-1", "product": "Cable, 2m", "total": 9},\n',
    '    {"id": "o-3", "user_id": "u-1", "product": "Cable, 2m", "total": 9},\n'
    '    {"id": "o-4", "user_id": "u-7", "product": "Desk mat", "total": 19},\n',
)
path.write_text(source)
PY
commit_all "Initial api"
add_origin

git checkout -q -b feature/ABC-61/order-reports
cat > api/app/reports.py <<'PY'
from app.http import response
from app.store import ORDERS


def totals_by_user():
    try:
        totals = {}
        for order in ORDERS:
            totals[order["user_id"]] = totals.get(order["user_id"], 0) + order["total"]
        return response(200, {"totals": totals})
    except Exception as error:
        return response(500, {"error": str(error)})


def top_products(limit):
    try:
        ranked = sorted(ORDERS, key=lambda order: order["total"], reverse=True)
        return response(200, {"products": [order["product"] for order in ranked[:limit]]})
    except Exception as error:
        return response(500, {"error": str(error)})


def order_count():
    try:
        return response(200, {"count": len(ORDERS)})
    except Exception as error:
        return response(500, {"error": str(error)})
PY
python3 - <<'PY'
from pathlib import Path

path = Path("api/app/orders.py")
source = path.read_text()
source = source.replace(
    '"product": order["product"], "owner": owner["email"]})',
    '"product": order["product"], "total": order["total"], "owner": owner["email"]})',
)
path.write_text(source)

path = Path("api/app/server.py")
source = path.read_text()
source = source.replace(
    "from app import auth, export, health, orders\n",
    "from app import auth, export, health, orders, reports\n",
)
source = source.replace(
    '    if path == "/orders/export":\n',
    '    if path == "/reports/totals":\n        return reports.totals_by_user()\n'
    '    if path == "/reports/top":\n        return reports.top_products(int(payload.get("limit", 3)))\n'
    '    if path == "/reports/count":\n        return reports.order_count()\n'
    '    if path == "/orders/export":\n',
)
path.write_text(source)
PY
cat > api/tests/test_reports.py <<'PY'
import json
import unittest

from app import orders, reports


class ReportsTest(unittest.TestCase):
    def test_totals_add_up_per_user(self):
        totals = json.loads(reports.totals_by_user()["body"])["totals"]
        self.assertEqual(totals["u-1"], 58)

    def test_top_products_keeps_the_limit(self):
        products = json.loads(reports.top_products(2)["body"])["products"]
        self.assertEqual(products, ["Monitor arm", "Keyboard"])

    def test_order_count(self):
        self.assertEqual(json.loads(reports.order_count()["body"])["count"], 4)

    def test_order_view_has_the_total(self):
        self.assertEqual(json.loads(orders.order_view("o-1")["body"])["total"], 49)
PY
commit_all "ABC-61 order reports and the total on an order"
git push -q origin feature/ABC-61/order-reports
git checkout -q main

mkdir -p .pr/61
git diff main...feature/ABC-61/order-reports > .pr/61/diff.patch
mkdir -p .pr/61/head
git archive feature/ABC-61/order-reports | tar -x -C .pr/61/head
cat > .pr/61/pr.json <<'JSON'
{
  "number": 61,
  "url": "https://github.com/acme/api/pull/61",
  "title": "ABC-61 Order reports",
  "state": "OPEN",
  "isDraft": false,
  "author": { "login": "mkowalski" },
  "baseRefName": "main",
  "headRefName": "feature/ABC-61/order-reports",
  "body": "Three report endpoints: totals per user, top products, order count. An order now also returns its total.\n\nTests: one per report, one for the total.",
  "statusCheckRollup": [{ "name": "test", "conclusion": "SUCCESS" }]
}
JSON
