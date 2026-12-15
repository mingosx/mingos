package main

import "os"

// Breaks: 开发标准 1.5「读取的代码本身住在入口、不包进入口文件以外的函数再由入口调」——only the
// file holding func main reads the environment.
func home() string { return os.Getenv("HOME") } // want
