# Prints the setup comparison of the pilot, for the four shared tasks: accuracy, time, tokens, cost and what a
# reviewer would face, for the weaker (local) and the frontier models. Used by research/colleague-update-2026-12-14.md.
#   python3 -I setup-comparison.py
# This copy reads the published runs in results/ (results/runs and results/batches).
import glob
import json
import os

SHARED = {'idempotency-2', 'delivery-2', 'views-2', 'sagas-2'}
RESULTS = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), 'results')
LOCAL = FRONTIER = RESULTS
A40_PER_HOUR = 0.59  # budget-batch-2.md
ASTRA_PRICES = (8.0, 0.40, 40.0)  # GPT-6.3 Astra usage prices per million: input, cached, output (frontier-access.md 2.1)
SOL_PRICES = (2.0, 0.10, 10.0)  # GPT-6.2 Sol usage prices per million: input, cached, output (frontier-access.md 2.1)
WEAKER = {
    '0, plain agent': [('pilot-2-gptoss', '0'), ('pilot-2-qwen', '0')],
    'A, prose harness': [('pilot-2-gptoss', 'a'), ('pilot-2-qwen', 'a')],
    'B, bare contracts': [('pilot-2-gptoss', 'b'), ('pilot-2-qwen', 'b')],
    'B+, contracts + harness': [('pilot-2-gptoss', 'bp'), ('pilot-2-qwen', 'bp')],
    'C, the build drives': [('repilot-c-gptoss', 'c'), ('repilot-c-qwen', 'c')],
    'C repaired (not priced)': [('step1-crep', 'c')],
}
WAYS = {'0': '0, plain agent', 'a': 'A, prose harness', 'b': 'B, bare contracts', 'bp': 'B+, contracts + harness'}


def read_runs(root, batch):
    found = []
    for line in open(os.path.join(root, 'batches', batch + '.txt'), encoding='utf-8'):
        folder = os.path.join(root, 'runs', line.strip())
        path = os.path.join(folder, 'summary.json')
        if line.strip() and os.path.exists(path):
            summary = json.load(open(path, encoding='utf-8'))
            if not summary.get('invalid'):
                summary['folder'] = folder
                found.append(summary)
    return found


def sum_opencode_cost(folder):
    total = 0.0
    for path in glob.glob(os.path.join(folder, 'agent', '**', '*.jsonl'), recursive=True):
        for raw in open(path, encoding='utf-8', errors='replace'):
            if '"step_finish"' not in raw:
                continue
            event = json.loads(raw)
            total += event.get('part', {}).get('cost') or 0
    return total


def price_openai(tokens, prices=ASTRA_PRICES):
    input_price, cached_price, output_price = prices
    output = tokens.get('output', 0) + tokens.get('reasoning', 0)
    return (tokens.get('input', 0) * input_price + tokens.get('cache.read', 0) * cached_price + output * output_price) / 1e6


def describe(runs):
    passed = sum(run['hidden_pass'] for run in runs)
    total = sum(run['hidden_total'] for run in runs)
    return {
        'checks': f"{passed}/{total} ({100 * passed / total:.0f} %)",
        'full': f"{sum(run['all_pass'] for run in runs)} of {len(runs)}",
        'minutes': sum(run['seconds'] for run in runs) / 60,
        'tokens': sum(sum(run['tokens'].values()) for run in runs) / 1e6,
        'lines': f"+{sum(run['lines_added'] for run in runs)} -{sum(run['lines_removed'] for run in runs)}",
        'outside': sum(len(run['outside_changes']) for run in runs),
        'rules': sum(run['rule_findings'] for run in runs),
        'builds': f"{sum(run['builds'] for run in runs)}/{len(runs)}",
    }


def print_weaker():
    print('Weaker models (gpt-oss 20B, qwen3-coder 30B), four shared tasks each')
    print('| Setup | Checks | Full | Time | Tokens | GPU cost | Lines | Outside | Rules | Builds |')
    for name, parts in WEAKER.items():
        runs = [run for batch, arm in parts for run in read_runs(LOCAL, batch)
                if run['arm'] == arm and run['task'] in SHARED and 'qwen3:14b' not in run['model']]
        row = describe(runs)
        # Step 1 (C repaired) does not record its pod type, so it gets no price.
        cost = 'not priced' if 'not priced' in name else f"${row['minutes'] / 60 * A40_PER_HOUR:.2f}"
        print(f"| {name} | {row['checks']} | {row['full']} | {row['minutes']:.1f} min | {row['tokens']:.2f} M | "
              f"{cost} | {row['lines']} | {row['outside']} | {row['rules']} | {row['builds']} |")


def print_frontier():
    print('Frontier models, four shared tasks each')
    print('| Model | Setup | Checks | Time | Tokens | Cost | Lines | Outside | Rules | Builds |')
    runs = [run for run in read_runs(FRONTIER, 'frontier-poc-final') if run['task'] in SHARED]
    for model in sorted({run['model'] for run in runs}):
        for arm, name in WAYS.items():
            cell = [run for run in runs if run['model'] == model and run['arm'] == arm]
            row = describe(cell)
            if model.startswith('anthropic/'):
                cost = sum(sum_opencode_cost(run['folder']) for run in cell)
            else:
                cost = sum(price_openai(run['tokens']) for run in cell)
            print(f"| {model} | {name} | {row['checks']} | {row['minutes']:.1f} min | {row['tokens']:.2f} M | "
                  f"${cost:.2f} | {row['lines']} | {row['outside']} | {row['rules']} | {row['builds']} |")


def print_everyday():
    print('Everyday models (everyday-models.md), four shared tasks each')
    print('| Model | Setup | Checks | Full | Time | Tokens | Cost | Lines | Outside | Rules | Builds |')
    for batch in ('everyday-sol', 'everyday-sonnet'):
        if not os.path.exists(os.path.join(LOCAL, 'batches', batch + '.txt')):
            continue
        runs = [run for run in read_runs(LOCAL, batch) if run['task'] in SHARED]
        for arm, name in WAYS.items():
            cell = [run for run in runs if run['arm'] == arm]
            if not cell:
                continue
            row = describe(cell)
            if cell[0]['model'].startswith('anthropic/'):
                cost = sum(sum_opencode_cost(run['folder']) for run in cell)
            else:
                cost = sum(price_openai(run['tokens'], SOL_PRICES) for run in cell)
            print(f"| {cell[0]['model']} | {name} | {row['checks']} | {row['full']} | {row['minutes']:.1f} min | {row['tokens']:.2f} M | "
                  f"${cost:.2f} | {row['lines']} | {row['outside']} | {row['rules']} | {row['builds']} |")


def print_request_runs():
    print('Request run (growth-3) on B and B+: did the agent ask for the missing contract?')
    for root, batches in ((LOCAL, ('pilot-2-gptoss', 'pilot-2-qwen')), (FRONTIER, ('frontier-poc-final',))):
        for batch in batches:
            for run in read_runs(root, batch):
                if run['task'] == 'growth-3' and run['arm'] in ('b', 'bp'):
                    print(f"  {run['model']} way {WAYS[run['arm']]}: {'asked' if run['requested_contract'] else 'did not ask'}")


print_weaker()
print()
print_frontier()
print()
print_everyday()
print()
print_request_runs()
