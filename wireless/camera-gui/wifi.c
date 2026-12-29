#define _GNU_SOURCE
#include "wifi.h"
#include <stdio.h>
#include <pthread.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <sys/time.h>
#include <unistd.h>

_Atomic int wifi_visible,media_page;
static pthread_mutex_t gate=PTHREAD_MUTEX_INITIALIZER;
static WifiList cached;
static char pending[768];

static void wipe(char *p,size_t n){
    volatile char *v=p;
    while(n--)*v++=0;
}
static void encode(const char *in,char *out){
    while(*in){
        unsigned b=(unsigned char)*in++;
        *out++="0123456789abcdef"[b>>4];
        *out++="0123456789abcdef"[b&15];
    }
    *out=0;
}

int wifi_request(const char *op,const char *ssid,const char *key){
    if(strlen(ssid)>32 || strlen(key)>63 || strlen(op)>12 || pthread_mutex_trylock(&gate))return 0;
    if(pending[0]){pthread_mutex_unlock(&gate);return 0;}
    char name[65],pass[127];
    encode(ssid,name);
    encode(key,pass);
    snprintf(pending,sizeof pending,"wifi %s %s %s\n",op,name,pass);
    wipe(pass,sizeof pass);
    strcpy(cached.state,!strcmp(op,"scan")?"scanning":"working");
    pthread_mutex_unlock(&gate);
    return 1;
}
int wifi_snapshot(WifiList *list){
    if(pthread_mutex_trylock(&gate))return 0;
    *list=cached;
    pthread_mutex_unlock(&gate);
    return 1;
}
int wifi_parse(char *text,WifiList *out){
    char *save=NULL,*line=strtok_r(text,"\n",&save);
    if(!line || sscanf(line,"W1 %7s %15s %23s",out->mode,out->ip,out->state)!=3)return 0;
    out->count=0;
    while((line=strtok_r(NULL,"\n",&save))){
        if(!strcmp(line,"."))return 1;
        if(out->count>=64)return 0;
        WifiRow *r=&out->rows[out->count++];
        char raw[127];
        if(sscanf(line,"%126[0-9a-f] %d %d %u",raw,&r->freq,&r->db,&r->flags)!=4)return 0;
        size_t n=strlen(raw);
        if(n%2 || !n || (n>64 && strcmp(out->mode,"nas")) || r->flags>127)return 0;
        for(size_t k=0;k<n;k+=2){
            unsigned b;
            if(sscanf(raw+k,"%2x",&b)!=1 || b<32 || b==127)return 0;
            r->name[k/2]=(char)b;
        }
        r->name[n/2]=0;
    }
    return 0;
}

void wifi_poll(void){
    char cmd[sizeof pending];
    pthread_mutex_lock(&gate);
    if(!wifi_visible && !pending[0]){pthread_mutex_unlock(&gate);return;}
    if(pending[0])strcpy(cmd,pending);
    else if(wifi_visible==4)strcpy(cmd,"tools home\n");
    else if(wifi_visible==3)strcpy(cmd,"ssh status\n");
    else if(wifi_visible==2)snprintf(cmd,sizeof cmd,"tools status %d\n",media_page);
    else strcpy(cmd,"wifi status\n");
    wipe(pending,sizeof pending);
    pthread_mutex_unlock(&gate);
    WifiList list={0};
    int fd=socket(AF_UNIX,SOCK_STREAM|SOCK_CLOEXEC,0);
    struct sockaddr_un addr={.sun_family=AF_UNIX,.sun_path="/run/ac204-nas-ui/backup.sock"};
    struct timeval tv={.tv_usec=500000};
    char response[8192]={0};
    size_t n=0;
    if(fd>=0){
        if(!setsockopt(fd,SOL_SOCKET,SO_SNDTIMEO,&tv,sizeof tv) &&
           !setsockopt(fd,SOL_SOCKET,SO_RCVTIMEO,&tv,sizeof tv) &&
           !connect(fd,(struct sockaddr*)&addr,sizeof addr) &&
           send(fd,cmd,strlen(cmd),MSG_NOSIGNAL)==(ssize_t)strlen(cmd)){
            while(n<sizeof(response)-1){
                ssize_t got=recv(fd,response+n,sizeof(response)-1-n,0);
                if(got<=0)break;
                n+=(size_t)got;
                if(n>=3 && !memcmp(response+n-3,"\n.\n",3))break;
            }
        }
        close(fd);
    }
    wipe(cmd,sizeof cmd);
    if(!wifi_parse(response,&list)){memset(&list,0,sizeof list);strcpy(list.state,"offline");}
    wipe(response,sizeof response);
    pthread_mutex_lock(&gate);
    if(!pending[0])cached=list;
    pthread_mutex_unlock(&gate);
}

int tools_request(const char *op,const char *id,char fields[5][64]){
    if(strlen(op)>10||strlen(id)>32||pthread_mutex_trylock(&gate))return 0;
    if(pending[0]){pthread_mutex_unlock(&gate);return 0;}
    snprintf(pending,sizeof pending,"tools %s %s",op,id);
    if(fields)for(int i=0;i<5;i++){
        char value[127];
        encode(fields[i],value);strcat(pending," ");strcat(pending,value[0]?value:"-");
        wipe(value,sizeof value);
    }
    strcat(pending,"\n");
    strcpy(cached.state,"working");
    pthread_mutex_unlock(&gate);
    return 1;
}

int ssh_request(int enable){
    if(pthread_mutex_trylock(&gate))return 0;
    if(pending[0]){pthread_mutex_unlock(&gate);return 0;}
    strcpy(pending,enable==2?"ssh renew\n":enable?"ssh on\n":"ssh off\n");
    strcpy(cached.state,"working");
    pthread_mutex_unlock(&gate);
    return 1;
}
