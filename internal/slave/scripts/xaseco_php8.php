<?php
// Diese Datei schreibt das Webinterface bei jedem Start.
// Functions that PHP no longer has, for older plugins of XAseco.
if (!function_exists('ereg')) {
	function gsw_regex($p, $flags = '') { return '~' . str_replace('~', '\~', $p) . '~' . $flags; }
	function ereg($p, $s, &$m = null) { return preg_match(gsw_regex($p), $s, $m) ? max(strlen($m[0]), 1) : false; }
	function eregi($p, $s, &$m = null) { return preg_match(gsw_regex($p, 'i'), $s, $m) ? max(strlen($m[0]), 1) : false; }
	function ereg_replace($p, $r, $s) { return preg_replace(gsw_regex($p), $r, $s); }
	function eregi_replace($p, $r, $s) { return preg_replace(gsw_regex($p, 'i'), $r, $s); }
	function split($p, $s, $n = -1) { return preg_split(gsw_regex($p), $s, $n); }
	function spliti($p, $s, $n = -1) { return preg_split(gsw_regex($p, 'i'), $s, $n); }
}
if (!function_exists('each')) {
	function each(&$a) {
		$k = key($a);
		if ($k === null) return false;
		$v = current($a);
		next($a);
		return array(1 => $v, 'value' => $v, 0 => $k, 'key' => $k);
	}
}
if (!function_exists('create_function')) {
	function create_function($args, $code) { return eval('return function(' . $args . ') {' . $code . '};'); }
}
if (!function_exists('get_magic_quotes_gpc')) {
	function get_magic_quotes_gpc() { return false; }
	function get_magic_quotes_runtime() { return false; }
	function set_magic_quotes_runtime($on) { return true; }
}
if (!function_exists('mysql_query')) {
	define('MYSQL_ASSOC', 1);
	define('MYSQL_NUM', 2);
	define('MYSQL_BOTH', 3);
	// They all use the connection of XAseco.
	function gsw_db() { return $GLOBALS['aseco']->db; }
	function mysql_connect() { return gsw_db(); }
	function mysql_pconnect() { return gsw_db(); }
	function mysql_select_db() { return true; }
	function mysql_set_charset() { return true; }
	function mysql_close() { return true; }
	function mysql_query($q) { return gsw_db()->query($q); }
	function mysql_error() { return gsw_db()->error; }
	function mysql_errno() { return gsw_db()->errno; }
	function mysql_insert_id() { return gsw_db()->insert_id; }
	function mysql_affected_rows() { return gsw_db()->affected_rows; }
	function mysql_real_escape_string($s) { return gsw_db()->real_escape_string((string)$s); }
	function mysql_escape_string($s) { return gsw_db()->real_escape_string((string)$s); }
	function mysql_num_rows($r) { return is_object($r) ? $r->num_rows : false; }
	function mysql_fetch_object($r) { return is_object($r) ? ($r->fetch_object() ?: false) : false; }
	function mysql_fetch_assoc($r) { return is_object($r) ? ($r->fetch_assoc() ?: false) : false; }
	function mysql_fetch_row($r) { return is_object($r) ? ($r->fetch_row() ?: false) : false; }
	function mysql_fetch_array($r, $how = 3) { return is_object($r) ? ($r->fetch_array($how) ?: false) : false; }
	function mysql_data_seek($r, $n) { return is_object($r) && $r->data_seek($n); }
	function mysql_free_result($r) { if (is_object($r)) $r->free(); return true; }
	function mysql_result($r, $row, $field = 0) {
		if (!is_object($r) || !$r->data_seek($row)) return false;
		$all = $r->fetch_array(3);
		return $all[$field] ?? false;
	}
}
