# AC204 临时 SSH 密码

先完成[机身 SSH 初始化](../deploy/README.md#可选的机身-ssh-开关)。原有纯公钥版 Dropbear 保留用于 SCP 和未安装本组件时的公钥登录。以下构建在 Linux 上使用 Zig、Dropbear 2024.86 源码、目标系统的 libpam.so.0 和 arm64 Linux-PAM 开发头文件。将库放在工作目录的 sysroot/libpam.so，头文件置于 sysroot/usr/include/security。仅使用可信来源，核对源码与依赖。

从本目录执行，工作目录和源码包路径由环境变量指定。使用干净的工作目录，确保 zig 在 PATH 中。

```sh
set -eu
src=$PWD
cd "$WORK"
echo "e78936dffc395f2e0db099321d6be659190966b99712b55c530dd0a1822e0a5e  $ARCHIVE" | sha256sum -c -
tar xjf "$ARCHIVE"
printf '%s\n' '#!/bin/sh' 'exec zig cc -target aarch64-linux-gnu.2.28 "$@"' >cc
chmod 700 cc
cp "$src/localoptions.h" dropbear-2024.86/
(
  cd dropbear-2024.86
  CC="$PWD/../cc" AR="zig ar" RANLIB="zig ranlib" \
    CFLAGS="-Os -I$PWD/../sysroot/usr/include" \
    LDFLAGS="-L$PWD/../sysroot -Wl,--allow-shlib-undefined" \
    ./configure --host=aarch64-linux-gnu --disable-zlib --enable-pam \
    --disable-lastlog --disable-utmp --disable-utmpx --disable-wtmp --disable-wtmpx --enable-bundled-libtom
  make -j4 PROGRAMS=dropbear
)
cp dropbear-2024.86/dropbear .
./cc -Wall -Wextra -Werror -shared -fPIC -Os -s -Wl,-z,relro,-z,now \
  -Isysroot/usr/include "$src/pam_camera.c" -Lsysroot -lpam -o pam_camera.so
sha256sum dropbear pam_camera.so
```

关闭机身 SSH。通过独立维护连接把两个产物和 [install_pin.py](../deploy/install_pin.py) 放到相机上新建的 root 私有临时目录（0700）。进入该目录执行下方命令，两个参数依次使用开发机输出的摘要。安装成功后清理临时文件。安装程序不会覆盖已有组件。升级管理服务和机身菜单后，从机身开启 SSH。

```sh
python3 -I -B install_pin.py "$SERVER_SHA256" "$MODULE_SHA256"
```

仅通过管理服务启动此版本。服务为该实例单独挂载 PAM 配置，直接运行二进制会使用系统 PAM 配置。临时密码只保存在内存中。相机每次验证时检查 wlan0 处于客户端模式、网络名称和地址未变、来源属于同一本地私有 IPv4 子网。路由器桥接的有线电脑也可能满足条件。请在可信网络使用，登录后拥有 root 权限。
