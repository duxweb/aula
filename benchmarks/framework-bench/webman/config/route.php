<?php

use app\controller\BenchController;
use Webman\Route;

Route::get('/api/ping', [BenchController::class, 'ping']);
Route::get('/api/items', [BenchController::class, 'listItems']);
Route::post('/api/items', [BenchController::class, 'createItem']);

Route::disableDefaultRoute();
