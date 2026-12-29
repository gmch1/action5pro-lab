// Local status protocol. Only the worker thread accesses the Unix socket.
#define _GNU_SOURCE
#include "gui.h"
#include <stdio.h>
#include <pthread.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/time.h>
#include <sys/un.h>
#include <unistd.h>

static const char *const phases[]={"offline","idle","connecting","scan","upload","verify",
    "recheck","stopping","verified","cancelled","empty","conflict","changed","deferred","failed",
    "pairing","countdown","restoring","restore_failed","storage","network","unconfigured","save_failed",
    "interrupted","previous","configured","checked","validating","full","paused","auth","share","unreachable","mismatch","permission",
    "power","hot","low","shooting","cleanup_failed","powerdown"};

uint64_t parse_job(const char *line){
    char phase[20],lab[6];
    unsigned pct,index,count;
    int end=0;
    if(sscanf(line,"v1 %19s %3u %6u %6u %5s%n",phase,&pct,&index,&count,lab,&end)!=5 ||
       strcmp(line+end,"\n") || pct>100 || index>count || count>999999 ||
       (strcmp(lab,"false") && strcmp(lab,"true")))return 0;
    for(unsigned i=1;i<sizeof(phases)/sizeof(*phases);i++){
        if(!strcmp(phase,phases[i]))return i | ((uint64_t)pct<<8) | ((uint64_t)index<<16)
            | ((uint64_t)count<<36) | ((uint64_t)(lab[0]=='t')<<56);
    }
    return 0;
}

static int query(const char *cmd,char *reply,size_t capacity){
    struct sockaddr_un addr={.sun_family=AF_UNIX,.sun_path="/run/ac204-nas-ui/backup.sock"};
    int fd=socket(AF_UNIX,SOCK_STREAM|SOCK_CLOEXEC,0);
    if(fd<0)return 0;
    struct timeval timeout={.tv_usec=400000};
    int result=0;
    if(setsockopt(fd,SOL_SOCKET,SO_SNDTIMEO,&timeout,sizeof(timeout)) ||
       setsockopt(fd,SOL_SOCKET,SO_RCVTIMEO,&timeout,sizeof(timeout)) ||
       connect(fd,(void *)&addr,sizeof(addr)) ||
       send(fd,cmd,strlen(cmd),MSG_NOSIGNAL)!=(ssize_t)strlen(cmd))goto done;

    size_t used=0;
    while(used<capacity-1){
        ssize_t n=recv(fd,reply+used,capacity-1-used,0);
        if(n<=0)break;
        used+=(size_t)n;
        if(reply[used-1]=='\n' && (reply[0]=='v' || (used>=3&&!memcmp(reply+used-3,"\n.\n",3)))){result=1;break;}
    }
done:
    close(fd);
    return result;
}

static pthread_mutex_t lock=PTHREAD_MUTEX_INITIALIZER;
static PairCode qr;
int copy_code(PairCode *out){
    if(pthread_mutex_trylock(&lock))return 0;
    *out=qr;
    pthread_mutex_unlock(&lock);
    return out->size!=0;
}

static void read_code(void){
    PairCode next={0};
    FILE *file=fopen("/run/ac204-nas-ui/pair","r");
    if(!file)return;
    int n;
    if(fscanf(file,"%d %12[0123456789ABCDEF]\n",&n,next.fingerprint)==2 &&
       n>=21 && n<=57 && strlen(next.fingerprint)==12){
        int i=0;
        for(;i<n*n;i++){
            int bit=fgetc(file);
            if(bit!='1' && bit!='0')break;
            next.matrix[i]=(bit=='1');
        }
        if(i==n*n){
            next.size=n;
            if(fscanf(file," %23[0-9.:] %8[0-9]",next.endpoint,next.pin)!=2||strlen(next.pin)!=8)
                next.endpoint[0]=0;
        }
    }
    fclose(file);
    pthread_mutex_lock(&lock);
    qr=next;
    pthread_mutex_unlock(&lock);
}

static Metrics snapshot={.pending=-1,.free=-1};

int parse_metrics(char *data,Metrics *m){
    char *save=NULL,*row=strtok_r(data,"\n",&save);
    if(!row || sscanf(row,"D1 %d %lld %lld %lld %lld %lld %lld %d %d %d %d %lld",
       &m->pending,&m->bytes,&m->free,&m->size,&m->sent,&m->rate,&m->eta,&m->files,
       &m->verified,&m->uploaded,&m->existing,&m->offset)!=12)return 0;
    m->count=0;m->audit=0;
    while((row=strtok_r(NULL,"\n",&save))){
        if(!strcmp(row,"."))return 1;
        if(!strcmp(row,"audit")){m->audit=1;continue;}
        if(m->count>=32)return 0;
        HistoryRow *r=&m->rows[m->count++];
        if(sscanf(row,"%15s %19s %lld %lld %d %d %d %d %lld %lld",r->date,r->phase,
           &r->size,&r->sent,&r->files,&r->verified,&r->uploaded,&r->existing,
           &r->seconds,&r->resumed)!=10)return 0;
        char *space=strchr(r->date,'_');
        if(space)*space=' ';
    }
    return 0;
}
static _Atomic unsigned generation;
int copy_metrics(Metrics *m){
    static unsigned previous;
    if(generation==previous || pthread_mutex_trylock(&lock))return 0;
    *m=snapshot;previous=generation;
    pthread_mutex_unlock(&lock);
    return 1;
}

void poll_job(void){
    static const char *const requests[]={"status\n","start\n","cancel\n","demo\n","pair\n","unpair\n","check\n","pause\n","discard\n","audit\n"};
    unsigned op=ac_status.operation;
    if(op>=sizeof(requests)/sizeof(*requests))return;
    int shutdown=!op && atomic_exchange(&ac_status.shutdown,0);
    char response[96]={0};
    uint64_t value=query(shutdown?"shutdown\n":requests[op],response,sizeof response)?parse_job(response):0;
    if(value && ac_status.panel_visible){
        char data[8192]={0};
        Metrics m={0};
        if(query("details\n",data,sizeof data) && parse_metrics(data,&m)){
            pthread_mutex_lock(&lock);
            if(memcmp(&snapshot,&m,sizeof m)){snapshot=m;generation++;}
            pthread_mutex_unlock(&lock);
        }
    }
    if(ac_status.playback){
        char answer[12]={0};
        ac_status.mark=query("playback\n",answer,sizeof answer)&&answer[0]>='1'&&answer[0]<='2'?answer[0]-'0':0;
    }else ac_status.mark=0;
    if((value&255)==PAIRING)read_code();
    ac_status.job=value;
    if(op)ac_status.operation=0;
}
