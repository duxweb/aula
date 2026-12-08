<?php

use App\Http\Controllers\BenchController;
use Illuminate\Support\Facades\Route;

Route::get('/ping', [BenchController::class, 'ping']);
Route::get('/items', [BenchController::class, 'index']);
Route::post('/items', [BenchController::class, 'store']);
