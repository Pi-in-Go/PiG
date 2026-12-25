@echo off
rem SPDX-License-Identifier: MIT
if "%~1"=="" (start "" "%~dp0..\pig-roam.exe") else "%~dp0..\pig-roam-cli.exe" %*
