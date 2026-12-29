#include "wifi.h"
#include <assert.h>
#include <string.h>
int main(void){
 WifiList l={0};
 char ssh[]="W1 ssh 192.0.2.1 on\n535348 2222 30 0\n.\n";
 assert(wifi_parse(ssh,&l)&&l.rows[0].freq==2222&&l.rows[0].db==30);
 char line[]="W1 sta 10.0.0.1 idle\n77696669 5200 -42 127\n.\n";
 assert(wifi_parse(line,&l)&&l.count==1&&!strcmp(l.rows[0].name,"wifi")&&l.rows[0].db==-42);
 char truncated[]="W1 ap - idle\n77696669 5200 -42 7\n";
 assert(!wifi_parse(truncated,&l));
 char invalid[]="W1 sta 10.1.2.3 busy\n00 0 0 0\n.\n";
 assert(!wifi_parse(invalid,&l));
 assert(wifi_request("scan","",""));
 assert(!wifi_request("join","busy","not-a-password"));
}
