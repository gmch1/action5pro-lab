#include "gui.h"
#include <assert.h>
#include <stdio.h>

AcStatus ac_status;
int main(void){
    uint64_t v=parse_job("v1 verify 54 3 7 true\n");
    assert((v&255)==VERIFY && ((v>>8)&255)==54 && ((v>>16)&0xfffff)==3 &&
           ((v>>36)&0xfffff)==7 && (v>>56)==1);
    assert(parse_job("v1 idle 0 0 0 false\n")==IDLE);
    assert(!parse_job("v1 idle 0 0 0 false"));
    assert(!parse_job("v1 idle 0 0 0 true\nextra"));
    assert(!parse_job("v1 verified 101 1 1 false\n"));
    assert(!parse_job("v1 upload 21 8 1 true\n"));
    assert(!parse_job("v1 undefined 0 0 0 false\n"));
    assert(parse_job("v1 paused 0 0 0 false\n")==PAUSED);
    assert(parse_job("v1 cleanup_failed 0 0 0 false\n")==CLEANUP_FAILED);
    puts("job protocol OK");
}
