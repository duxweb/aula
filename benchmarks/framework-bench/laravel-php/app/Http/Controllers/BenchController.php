<?php

namespace App\Http\Controllers;

use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;

class BenchController extends Controller
{
    public function ping(): JsonResponse
    {
        return response()->json([
            'ok' => true,
            'framework' => 'laravel-php',
        ]);
    }

    public function index(Request $request): JsonResponse
    {
        $page = max(1, (int) $request->query('page', 1));
        $pageSize = max(1, min(100, (int) $request->query('pageSize', 20)));
        $status = trim((string) $request->query('status', ''));
        $offset = ($page - 1) * $pageSize;

        $query = DB::table('items')
            ->select(['id', 'code', 'name', 'status', 'price', 'created_at']);

        if ($status !== '') {
            $query->where('status', $status);
        }

        $total = (clone $query)->count();

        $rows = $query
            ->orderByDesc('id')
            ->offset($offset)
            ->limit($pageSize)
            ->get()
            ->map(static fn (object $row): array => [
                'id' => (int) $row->id,
                'code' => (string) $row->code,
                'name' => (string) $row->name,
                'status' => (string) $row->status,
                'price' => (int) $row->price,
                'created_at' => (string) $row->created_at,
            ])
            ->all();

        return response()->json([
            'data' => $rows,
            'total' => (int) $total,
            'page' => $page,
            'pageSize' => $pageSize,
        ]);
    }

    public function store(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'name' => ['required', 'string', 'max:100'],
            'price' => ['required', 'integer', 'min:0'],
            'status' => ['required', 'string', 'in:active,archived'],
        ]);

        $code = 'LRV-' . bin2hex(random_bytes(8));
        $createdAt = gmdate('Y-m-d\TH:i:s\Z');

        $id = DB::table('items')->insertGetId([
            'code' => $code,
            'name' => $validated['name'],
            'status' => $validated['status'],
            'price' => (int) $validated['price'],
            'created_at' => $createdAt,
        ]);

        return response()->json([
            'id' => (int) $id,
            'code' => $code,
            'name' => $validated['name'],
            'status' => $validated['status'],
            'price' => (int) $validated['price'],
            'created_at' => $createdAt,
        ], 201);
    }
}
